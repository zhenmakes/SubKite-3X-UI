// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/riverqueue/river"

	"subkite.local/subscriptions/internal/inbox"
	"subkite.local/subscriptions/internal/lines"
	"subkite.local/subscriptions/internal/reminders"
	"subkite.local/subscriptions/internal/store"
)

// Panel applies the absolute target and checks it by reading it back.
// A zero expiry means a disabled, pre-provisioned line.
type Panel interface {
	Ensure(context.Context, Target) error
	// ResetQuota replaces the exact local bindings in the subscription transaction.
	ResetQuota(context.Context, *sql.Tx, []Target, int64) error
	// Check reports every bound code for one subscription and whether
	// its current binding matches the requested target exactly.
	Check(context.Context, []Target) (map[string]bool, error)
}
type Target struct {
	Subscriber, Line string
	PanelID          string
	InboundID        int
	Version          int32
	Quota            int64
	Expires          time.Time
}

func lineTargets(sub store.Subscription, items []lines.Item) []Target {
	targets := make([]Target, len(items))
	for i, item := range items {
		targets[i] = Target{
			Subscriber: sub.ID, Line: item.Code, PanelID: item.PanelID, InboundID: item.InboundID,
			Version: sub.Version, Quota: sub.QuotaBytes, Expires: sub.ExpiresAt.Time,
		}
	}
	return targets
}

type Deliver struct {
	Order   string `json:"order"`
	Version int32  `json:"version"`
	Attempt int    `json:"attempt"`
}

func (Deliver) Kind() string { return "deliver_v1" }
func (s *Service) enqueue(ctx context.Context, tx *sql.Tx, id string, version int32, attempt int, run time.Time) error {
	_, err := s.jobs.InsertTx(ctx, tx, Deliver{id, version, attempt}, &river.InsertOpts{ScheduledAt: run})
	return err
}

type deliveryWorker struct {
	river.WorkerDefaults[Deliver]
	s *Service
}

func (w *deliveryWorker) Work(ctx context.Context, j *river.Job[Deliver]) error {
	return w.s.deliver(ctx, j.Args)
}

type delivery struct {
	order   store.Order
	sub     store.Subscription
	attempt int
	version int32
}

func (s *Service) lockDelivery(ctx context.Context, tx *sql.Tx, id string) (d delivery, err error) {
	q := s.locked(tx)
	if d.order, err = q.LockOrder(ctx, id); err != nil {
		return
	}
	if !d.order.SubscriptionID.Valid {
		return d, ErrConflict
	}
	if d.sub, err = q.LockSubscription(ctx, d.order.SubscriptionID.String); err != nil {
		return
	}
	err = tx.QueryRowContext(ctx, s.pool.ForUpdate(`SELECT t.attempt,e.version
	  FROM delivery_tasks t JOIN entitlements e ON e.order_id=t.order_id
	  WHERE t.order_id=$1 AND e.subscription_id=$2`), id, d.sub.ID).Scan(&d.attempt, &d.version)
	return
}
func (d delivery) current(a Deliver) bool {
	return !d.sub.RefundHold && (d.order.Status == "processing" || d.order.Status == "partial") &&
		d.attempt == a.Attempt && d.version == a.Version && d.sub.Version == a.Version &&
		d.sub.DeliveredVersion < d.sub.Version
}

func (s *Service) ensureLines(ctx context.Context, sub store.Subscription, items []lines.Item) (bool, error) {
	// A crash can leave an applied target without a recorded success, or
	// a previous phase's "ready" next to a still disabled binding.
	targets := lineTargets(sub, items)
	applied, err := s.panel.Check(ctx, targets)
	if err != nil {
		return false, err
	}
	ready := true
	for i, target := range targets {
		if !applied[target.Line] {
			if err := s.panel.Ensure(ctx, target); err != nil {
				items[i].Status = "failed"
				ready = false
				continue
			}
		}
		items[i].Status = "ready"
	}
	return ready, nil
}

func (s *Service) deliver(ctx context.Context, a Deliver) error {
	// Read a bounded snapshot, then release all locks before network calls.
	var d delivery
	err := s.pool.InTx(ctx, func(tx *sql.Tx) error {
		var e error
		d, e = s.lockDelivery(ctx, tx, a.Order)
		return e
	})
	if err != nil || !d.current(a) {
		return err
	}
	if d.sub.Paused {
		return river.JobSnooze(time.Minute)
	}
	items, err := lines.Decode(d.order.LineSnapshot)
	if err != nil {
		return ErrUnavailable
	}
	var lease *clientLease
	if d.sub.XuiDelivery != d.order.XuiDelivery || d.sub.AutoDelivery != d.order.AutoDelivery {
		return ErrConflict
	}
	if d.sub.XuiDelivery {
		if !s.samePanel(d.order.LineSnapshot, d.order.AutoDelivery) {
			return river.JobSnooze(time.Minute)
		}
		lease, err = s.claimClient(ctx, d.sub.ID, false)
		if err != nil {
			return err
		}
		if lease == nil {
			return river.JobSnooze(10 * time.Second)
		}
		defer lease.release()
		ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
		defer cancel()
		return s.runDelivery(ctx, a, d, items, lease)
	}
	return s.runDelivery(ctx, a, d, items, nil)
}

func (s *Service) runDelivery(ctx context.Context, a Deliver, d delivery, items []lines.Item, lease *clientLease) error {
	for {
		var ready bool
		var err error
		if lease == nil {
			ready, err = s.ensureLines(ctx, d.sub, items)
		} else {
			ready, err = s.ensurePanelClient(ctx, d, a, items, lease)
		}
		if err != nil {
			return err
		}
		activate := false
		err = s.pool.InTx(ctx, func(tx *sql.Tx) error {
			current, e := s.lockDelivery(ctx, tx, a.Order)
			// A duplicate worker can already have advanced from disabled
			// preparation to activation within the very same attempt.
			if e != nil || !current.current(a) || current.sub.ExpiresAt.Valid != d.sub.ExpiresAt.Valid {
				return e
			}
			if current.sub.Paused {
				return river.JobSnooze(time.Minute)
			}
			if !ready || current.sub.ExpiresAt.Valid {
				return s.finishDelivery(ctx, tx, current, items, ready)
			}
			// Prepared lines are still disabled. Reset every line to pending
			// atomically with the start of the term so a crash is resumable.
			activate = true
			d = current
			snapshot, e := pendingSnapshot(items)
			if e != nil {
				return e
			}
			start := time.Now().UTC().Truncate(time.Microsecond)
			expiry := start.AddDate(0, 0, int(d.order.Days))
			if d.order.Months > 0 {
				expiry = monthBoundary(start, int(d.order.Months))
				next := monthBoundary(start, 1)
				if _, e = tx.ExecContext(ctx, "UPDATE subscriptions SET cycle_anchor_at=$2,next_reset_at=$3 WHERE id=$1", d.sub.ID, start, next); e != nil {
					return e
				}
			}
			d.sub.ExpiresAt = sql.NullTime{Time: expiry, Valid: true}
			if _, e = tx.ExecContext(ctx, "UPDATE entitlements SET expires_at=$2 WHERE order_id=$1", a.Order, expiry); e != nil {
				return e
			}
			return d.saveProgress(ctx, tx, snapshot, "processing")
		})
		if err != nil || !activate {
			return err
		}
	}
}

func (d delivery) saveProgress(ctx context.Context, tx *sql.Tx, snapshot, status string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE orders SET line_snapshot=$2,status=$3 WHERE id=$1`, d.order.ID, snapshot, status); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE subscriptions SET line_snapshot=$2,expires_at=$3,updated_at=CURRENT_TIMESTAMP,
	  delivered_version=CASE WHEN $4 THEN version ELSE delivered_version END WHERE id=$1`, d.sub.ID, snapshot, d.sub.ExpiresAt, status == "delivered")
	return err
}

func (s *Service) finishDelivery(ctx context.Context, tx *sql.Tx, d delivery, items []lines.Item, ready bool) error {
	snapshot, err := lines.Encode(items)
	if err != nil {
		return err
	}
	status := "delivered"
	var next sql.NullTime
	if !ready {
		status = "failed"
		delays := []time.Duration{15 * time.Second, time.Minute, 3 * time.Minute, 8 * time.Minute}
		if d.attempt < len(delays) {
			status = "partial"
			base := d.order.PaidAt
			if d.order.GrantedAt.Valid {
				base = d.order.GrantedAt
			}
			next = sql.NullTime{Time: base.Time.UTC().Add(delays[d.attempt]), Valid: true}
			if err = s.enqueue(ctx, tx, d.order.ID, d.version, d.attempt+1, next.Time); err != nil {
				return err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE delivery_tasks SET attempt=attempt+1,next_run=$2,
	  completed_at=CASE WHEN $3 THEN CURRENT_TIMESTAMP END WHERE order_id=$1`, d.order.ID, next, ready); err != nil {
		return err
	}
	if err = d.saveProgress(ctx, tx, snapshot, status); err != nil {
		return err
	}
	action := "delivery." + status
	if ready {
		err = reminders.Emit(ctx, tx, d.order.OwnerID, action, d.order.ID, d.order.PlanName, "", time.Now())
	} else {
		err = inbox.Add(ctx, tx, d.order.OwnerID, action, d.order.ID, d.order.PlanName)
	}
	if err != nil {
		return err
	}
	var detail strings.Builder
	fmt.Fprintf(&detail, "attempt=%d version=%d", d.attempt, d.version)
	for _, item := range items {
		fmt.Fprintf(&detail, " %s=%s", item.Code, item.Status)
	}
	return audit(ctx, tx, "", d.order.ID, action, detail.String())
}

func (s *Service) Retry(ctx context.Context, actor, id, reason string) (order store.Order, err error) {
	err = s.pool.InTx(ctx, func(tx *sql.Tx) error {
		d, e := s.lockDelivery(ctx, tx, id)
		if e != nil {
			return e
		}
		if (d.order.Status != "partial" && d.order.Status != "failed") || d.sub.Paused ||
			d.version != d.sub.Version || d.sub.DeliveredVersion == d.sub.Version {
			return ErrConflict
		}
		if d.sub.XuiDelivery && !s.samePanel(d.sub.LineSnapshot, d.sub.AutoDelivery) {
			return ErrDisabled
		}
		// Invalidate any existing delayed message without losing its audit trail.
		if _, e = tx.ExecContext(ctx, "UPDATE delivery_tasks SET attempt=attempt+1,next_run=CURRENT_TIMESTAMP WHERE order_id=$1", id); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, "UPDATE orders SET status='processing' WHERE id=$1", id); e != nil {
			return e
		}
		if e = s.enqueue(ctx, tx, id, d.sub.Version, d.attempt+1, time.Time{}); e != nil {
			return e
		}
		order = d.order
		order.Status = "processing"
		return audit(ctx, tx, actor, id, "delivery.retry", reason)
	})
	return
}

func (s *Service) Pause(ctx context.Context, actor, id, reason string, paused bool) (sub store.Subscription, err error) {
	err = s.pool.InTx(ctx, func(tx *sql.Tx) error {
		q := s.locked(tx)
		prev, e := q.LockSubscription(ctx, id)
		if e != nil {
			return e
		}
		if prev.RefundHold {
			return ErrDisabled
		}
		if prev.Paused == paused {
			return ErrConflict
		}
		// Recovering a trusted reading does not grant access on its own.
		// Removing a test pause from a depleted subscription leaves it
		// exhausted. The worker keeps the client off until an approved top-up.
		if !paused && (prev.XuiDelivery && prev.UsageReview || prev.ExpiresAt.Valid &&
			(!time.Now().Before(prev.ExpiresAt.Time) || !prev.XuiDelivery && prev.UsedBytes >= prev.QuotaBytes)) {
			return ErrDisabled
		}
		sub, e = q.ActivateSubscription(ctx, store.ActivateSubscriptionParams{ID: id, Paused: paused})
		if e != nil {
			return e
		}
		if sub.XuiDelivery {
			if !s.samePanel(sub.LineSnapshot, sub.AutoDelivery) {
				return ErrDisabled
			}
			if e = requestSync(ctx, tx, id, true); e != nil {
				return e
			}
			sub.XuiSyncPending = true
		}
		action := "subscription.resume"
		if paused {
			action = "subscription.pause"
		}
		if e = inbox.Add(ctx, tx, sub.OwnerID, action, sub.ID, sub.PlanName); e != nil {
			return e
		}
		return audit(ctx, tx, actor, id, action, reason)
	})
	return
}
