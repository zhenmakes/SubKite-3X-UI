// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

// Package commerce owns orders, entitlement targets and delivery. All money
// uses minor units and all byte counts remain integers until the HTTP boundary.
package commerce

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/billing"
	"subkite.local/subscriptions/internal/lines"
	"subkite.local/subscriptions/internal/payments"
	"subkite.local/subscriptions/internal/store"
)

var (
	ErrOrderingPaused = errors.New("new orders paused")
	ErrPlanChanged    = errors.New("plan has changed")
	ErrInvalid        = errors.New("invalid purchase")
	ErrConflict       = errors.New("state conflict")
	ErrDisabled       = errors.New("subscription restricted")
	ErrSignature      = errors.New("invalid payment signature")
	ErrUnavailable    = lines.ErrUnavailable
)

type Service struct {
	pool            *db.DB
	jobs            *river.Client[*sql.Tx]
	panel           Panel
	key             []byte
	xui             *panelDelivery
	paymentOrigin   string
	epusdtTransport http.RoundTripper
}

// New creates either a producer-only client or a producer plus workers.
// No payment provider or external delivery panel is enabled by default.
func New(pool *db.DB, panel Panel, key []byte, consume bool) (*Service, error) {
	s := &Service{pool: pool, panel: panel, key: key}
	config := &river.Config{}
	if consume {
		workers := river.NewWorkers()
		river.AddWorker(workers, &deliveryWorker{s: s})
		river.AddWorker(workers, &compensationWorker{s: s})
		config.Workers = workers
		maxWorkers := 4
		if pool.SQLite() {
			maxWorkers = 1
		}
		config.Queues = map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: maxWorkers}}
	}
	jobs, err := river.NewClient(pool.RiverDriver(), config)
	if err != nil {
		return nil, err
	}
	s.jobs = jobs
	return s, nil
}
func (s *Service) Start(ctx context.Context) error { return s.jobs.Start(ctx) }
func (s *Service) Stop(ctx context.Context) error  { return s.jobs.Stop(ctx) }

func audit(ctx context.Context, tx *sql.Tx, actor, subject, action, detail string) error {
	var actorID any
	if actor != "" {
		actorID = actor
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO audit_log(actor_id,subject,action,detail) VALUES($1,$2,$3,$4)", actorID, subject, action, detail)
	return err
}

type Purchase struct {
	Owner, Plan, Request, Kind, Target, Revision string
	Months                                       int
}

func (p Purchase) matches(o store.Order) bool {
	return p.Plan == o.PlanID && p.Target == o.TargetID && p.Kind == o.Kind && p.Months == int(o.Months)
}
func (p Purchase) validate() error {
	if len(p.Request) < 8 || len(p.Request) > 128 || strings.TrimSpace(p.Request) != p.Request || p.Plan == "" {
		return ErrInvalid
	}
	switch p.Kind {
	case "purchase":
		if p.Target != "" {
			return ErrInvalid
		}
	case "renew", "topup":
		if p.Target == "" || (p.Kind == "topup" && p.Months != 0) {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	return nil
}

// Reset progress without changing the order or identity of the lines.
func pendingSnapshot(items []lines.Item) (string, error) {
	for i := range items {
		items[i].Status = "pending"
	}
	return lines.Encode(items)
}

func (s *Service) Create(ctx context.Context, p Purchase) (order store.Order, err error) {
	if err = p.validate(); err != nil {
		return
	}
	err = s.pool.InTx(ctx, func(tx *sql.Tx) error {
		q := s.locked(tx)
		// Lock the site policy before the plan, as catalog edits do. Reading
		// the request key after any wait also sees an order committed just
		// before a pause. A missing settings row keeps the default open.
		var paused bool
		query := s.pool.ForShare("SELECT ordering_paused FROM site_settings WHERE id=1")
		if e := tx.QueryRowContext(ctx, query).Scan(&paused); e != nil && !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		prevKey := store.PreviousRequestParams{OwnerID: p.Owner, RequestID: p.Request}
		prev, e := q.PreviousRequest(ctx, prevKey)
		if e == nil {
			if !p.matches(prev) {
				return ErrConflict
			}
			order = prev
			return nil
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if paused {
			return ErrOrderingPaused
		}
		plan, e := q.PlanForPurchase(ctx, p.Plan)
		if p.Revision != "" && errors.Is(e, sql.ErrNoRows) {
			return ErrPlanChanged
		}
		if e != nil {
			return e
		}
		if p.Revision != "" && p.Revision != strconv.Itoa(int(plan.Revision)) {
			return ErrPlanChanged
		}
		var items []lines.Item
		amount, days, quota := plan.PriceMinor, plan.Days, plan.QuotaBytes
		if p.Kind == "topup" {
			amount, days, quota = plan.TopupMinor, 0, plan.TopupBytes
		} else if plan.Periods != "[]" || p.Months != 0 {
			var ok bool
			if amount, ok = billing.Price(plan.Periods, p.Months); !ok {
				return ErrInvalid
			}
			days = 0
		}
		automatic := plan.AutoDelivery
		real := automatic
		if p.Kind == "purchase" {
			items, e = lines.ForPlan(ctx, tx, p.Plan)
			if e != nil {
				return e
			}
		} else {
			sub, e := q.LockSubscription(ctx, p.Target)
			if e != nil {
				return e
			}
			if sub.OwnerID != p.Owner {
				return sql.ErrNoRows
			}
			if !canAdd(sub, p.Plan, time.Now()) {
				return ErrDisabled
			}
			real, automatic = sub.XuiDelivery, sub.AutoDelivery
			if p.Kind == "renew" {
				if (p.Months > 0) != (sub.MonthlyQuotaBytes > 0) {
					return ErrPlanChanged
				}
				if p.Months > 0 {
					quota = sub.MonthlyQuotaBytes
				}
			}
			if real && (!s.samePanel(sub.LineSnapshot, sub.AutoDelivery) || sub.XuiSyncPending || sub.UsageReview) {
				return ErrDisabled
			}
			// Increases keep the original line identities and bindings, even
			// when a later revision of the plan sells a different set.
			items, e = lines.Decode(sub.LineSnapshot)
			if e != nil {
				return ErrUnavailable
			}
		}
		if automatic {
			if _, e = s.resolveAuto(ctx, tx, items, p.Kind == "purchase"); e != nil {
				return e
			}
		}
		snapshot, e := pendingSnapshot(items)
		if e != nil {
			return e
		}
		in := store.CreateOrderParams{
			ID: uuid.NewString(), OwnerID: p.Owner, RequestID: p.Request, Kind: p.Kind, TargetID: p.Target,
			PlanID: plan.ID, PlanName: plan.Name, AmountMinor: amount, Currency: plan.Currency,
			Days: days, Months: int32(p.Months), QuotaBytes: quota, LineSnapshot: snapshot, XuiDelivery: real,
		}
		if automatic {
			in.AutoDelivery, in.AutoPanelID = true, s.DeliveryPanelID()
		}
		order, e = q.CreateOrder(ctx, in)
		if errors.Is(e, sql.ErrNoRows) {
			// A concurrent identical request won the unique key while we waited.
			order, e = q.PreviousRequest(ctx, prevKey)
			if e == nil && !p.matches(order) {
				return ErrConflict
			}
			return e
		}
		if e != nil {
			return e
		}
		// A Stripe Checkout Session needs at least 30 minutes. Only new
		// eligible orders get a longer window. Retries keep their snapshot.
		if (!real || automatic) && stripeAmount(order) {
			enabled, err := payments.StripeEnabled(ctx, tx, automatic)
			if err != nil {
				return err
			}
			if enabled {
				order.PayBefore.Time = order.CreatedAt.Time.UTC().Add(time.Hour)
				if _, err := tx.ExecContext(ctx, "UPDATE orders SET pay_before=$1 WHERE id=$2", order.PayBefore.Time, order.ID); err != nil {
					return err
				}
			}
		}
		if e = audit(ctx, tx, p.Owner, order.ID, "order.created", p.Kind); e != nil {
			return e
		}
		if automatic {
			return audit(ctx, tx, p.Owner, order.ID, "order.xui_auto", p.Kind)
		}
		return nil
	})
	return
}

func OrderStatus(o store.Order, now time.Time) string {
	if o.Status == "review" && o.ReviewPending == 0 && o.ReviewReturned > 0 {
		return "returned"
	}
	if o.Status == "pending" && !now.Before(o.PayBefore.Time) {
		return "expired"
	}
	return o.Status
}
func SubscriptionStatus(sub store.Subscription, now time.Time) string {
	switch {
	case sub.Paused:
		return "paused"
	case !sub.ExpiresAt.Valid || sub.DeliveredVersion == 0:
		return "provisioning"
	case !now.Before(sub.ExpiresAt.Time):
		return "expired"
	case sub.UsedBytes >= sub.QuotaBytes:
		return "exhausted"
	case sub.DeliveredVersion < sub.Version:
		return "provisioning"
	default:
		return "active"
	}
}
func canAdd(sub store.Subscription, plan string, now time.Time) bool {
	status := SubscriptionStatus(sub, now)
	return sub.PlanID == plan && (status == "active" || status == "exhausted") && sub.DeliveredVersion == sub.Version &&
		(!sub.XuiDelivery || !resetDue(sub, now) && sub.ResetPreviousQuota == 0)
}
func (s *Service) Cancel(ctx context.Context, id, owner string) (o store.Order, err error) {
	err = s.pool.InTx(ctx, func(tx *sql.Tx) error {
		var e error
		o, e = s.locked(tx).LockOrder(ctx, id)
		if e != nil {
			return e
		}
		if o.OwnerID != owner {
			return sql.ErrNoRows
		}
		if o.Status == "cancelled" {
			return nil
		}
		if OrderStatus(o, time.Now()) != "pending" {
			return ErrConflict
		}
		if _, e = tx.ExecContext(ctx, "UPDATE orders SET status='cancelled' WHERE id=$1", id); e != nil {
			return e
		}
		o.Status = "cancelled"
		return audit(ctx, tx, owner, id, "order.cancelled", "")
	})
	return
}
