// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"subkite.local/subscriptions/internal/inbox"
	"subkite.local/subscriptions/internal/store"
)

// Grant uses the immutable order snapshot as the specification of the gift.
// It never fabricates a payment, changes the price or accepts a user ID from
// the caller. Cancellation, settlement and grants serialize on the same row.
func (s *Service) Grant(ctx context.Context, actor, id, reason string, xuiDelivery bool) (o store.Order, err error) {
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n < 2 || n > 300 || !utf8.ValidString(reason) || strings.ContainsRune(reason, 0) {
		return o, ErrInvalid
	}
	err = s.pool.InTx(ctx, func(tx *sql.Tx) error {
		q := s.locked(tx)
		var e error
		o, e = q.LockOrder(ctx, id)
		if e != nil {
			return e
		}
		if OrderStatus(o, time.Now()) != "pending" || o.PaidAt.Valid || o.GrantedAt.Valid ||
			o.SubscriptionID.Valid || o.ReviewPending != 0 || o.LegacyPayment {
			return ErrConflict
		}
		if (o.AutoDelivery || o.Kind != "purchase") && o.XuiDelivery != xuiDelivery {
			return ErrDisabled
		}
		// A signed checkout URL may still settle. Do not mix a gift and a
		// payment on one order. Checkout also locks the order before issuing it.
		payment, e := q.OrderPayment(ctx, id)
		if e != nil {
			return e
		}
		if payment.Provider != "" {
			return ErrConflict
		}
		expiry, e := s.increaseExpiry(ctx, tx, q, o)
		if e != nil {
			return e
		}
		if e = s.adminAccess(ctx, tx, actor, o.OwnerID); e != nil {
			return e
		}
		var selected []endpoint
		if xuiDelivery {
			selected, e = s.approve(ctx, tx, o, actor, reason)
			if e != nil {
				return e
			}
		}
		if _, e = tx.ExecContext(ctx, "UPDATE orders SET granted_at=CURRENT_TIMESTAMP WHERE id=$1", id); e != nil {
			return e
		}
		if e = s.fulfill(ctx, tx, o, expiry, selected); e != nil {
			return e
		}
		if e = inbox.Add(ctx, tx, o.OwnerID, "order.granted", id, o.PlanName); e != nil {
			return e
		}
		if e = audit(ctx, tx, actor, id, "order.granted", reason); e != nil {
			return e
		}
		o, e = q.FindOrder(ctx, id)
		return e
	})
	return
}

// Lock the target and validate it again just before applying an increase.
func (s *Service) increaseExpiry(ctx context.Context, tx *sql.Tx, q lockedQueries, o store.Order) (sql.NullTime, error) {
	if o.Kind == "purchase" {
		return sql.NullTime{}, nil
	}
	target, err := q.LockSubscription(ctx, o.TargetID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return sql.NullTime{}, err
	}
	now := time.Now().UTC()
	if err != nil || target.OwnerID != o.OwnerID || target.XuiDelivery != o.XuiDelivery || target.AutoDelivery != o.AutoDelivery ||
		(target.XuiDelivery && (target.XuiSyncPending || target.UsageReview)) || !canAdd(target, o.PlanID, now) {
		return sql.NullTime{}, ErrDisabled
	}
	// A payment crossing the boundary must not lose a newly purchased top-up.
	if resetDue(target, now) {
		if err = s.resetQuota(ctx, tx, &target, now); err != nil {
			return sql.NullTime{}, err
		}
	}
	if o.Kind == "renew" && target.MonthlyQuotaBytes > 0 {
		if o.Months <= 0 || !target.CycleAnchorAt.Valid || o.QuotaBytes != target.MonthlyQuotaBytes {
			return sql.NullTime{}, ErrDisabled
		}
		expiry := monthBoundary(target.CycleAnchorAt.Time, int(target.TermMonths)+int(o.Months))
		var bonus int
		if err = tx.QueryRowContext(ctx, "SELECT COALESCE(SUM(days),0) FROM compensations WHERE subscription_id=$1 AND applied", target.ID).Scan(&bonus); err != nil {
			return sql.NullTime{}, err
		}
		expiry = expiry.AddDate(0, 0, bonus)
		if expiry.Year() > 9999 || !expiry.After(target.ExpiresAt.Time) {
			return sql.NullTime{}, ErrDisabled
		}
		return sql.NullTime{Time: expiry, Valid: true}, nil
	}
	if o.Months != 0 || target.QuotaBytes > math.MaxInt64-o.QuotaBytes {
		return sql.NullTime{}, ErrDisabled
	}
	return sql.NullTime{Time: target.ExpiresAt.Time.UTC().AddDate(0, 0, int(o.Days)), Valid: true}, nil
}

// Both confirmed payments and grants issue one entitlement and one task
// atomically. Never downgrade a panel entitlement to a local sample.
func (s *Service) fulfill(ctx context.Context, tx *sql.Tx, o store.Order, expiry sql.NullTime, selected []endpoint) error {
	if o.XuiDelivery && len(selected) == 0 {
		return ErrConflict
	}
	q := s.locked(tx)
	var sub store.Subscription
	var err error
	if o.Kind == "purchase" {
		var monthly int64
		if o.Months > 0 {
			monthly = o.QuotaBytes
		}
		sub, err = q.CreateSubscription(ctx, store.CreateSubscriptionParams{
			MonthlyQuotaBytes: monthly, TermMonths: o.Months,
			ID: uuid.NewString(), OwnerID: o.OwnerID, PlanID: o.PlanID, PlanName: o.PlanName,
			QuotaBytes: o.QuotaBytes, LineSnapshot: o.LineSnapshot, XuiDelivery: len(selected) > 0, AutoDelivery: o.AutoDelivery,
		})
	} else {
		increment := o.QuotaBytes
		if o.Months > 0 {
			increment = 0 // Renewal extends access without refreshing the current cycle.
		}
		sub, err = q.ApplyIncrease(ctx, store.ApplyIncreaseParams{
			ID: o.TargetID, IncrementBytes: increment, ExtraMonths: o.Months, NewExpiry: expiry, LineSnapshot: o.LineSnapshot,
		})
	}
	if err != nil {
		return err
	}
	if sub.XuiDelivery {
		if err = s.bindTargets(ctx, tx, sub, o.AutoPanelID, selected); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO entitlements(order_id,subscription_id,version,quota_bytes,expires_at)
		VALUES ($1,$2,$3,$4,$5)`, o.ID, sub.ID, sub.Version, sub.QuotaBytes, sub.ExpiresAt); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO delivery_tasks(order_id) VALUES ($1)", o.ID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE orders SET status='processing',subscription_id=$2,xui_delivery=$3 WHERE id=$1", o.ID, sub.ID, sub.XuiDelivery); err != nil {
		return err
	}
	return s.enqueue(ctx, tx, o.ID, sub.Version, 0, time.Time{})
}
