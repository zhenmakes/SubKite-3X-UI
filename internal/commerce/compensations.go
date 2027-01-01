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
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/riverqueue/river"

	"subkite.local/subscriptions/internal/inbox"
	"subkite.local/subscriptions/internal/store"
)

type compensationDelivery struct {
	Subscription string `json:"subscription"`
	Version      int32  `json:"version"`
}

func (compensationDelivery) Kind() string { return "compensate_v1" }

type compensationWorker struct {
	river.WorkerDefaults[compensationDelivery]
	s *Service
}

func (w *compensationWorker) Work(ctx context.Context, j *river.Job[compensationDelivery]) error {
	return w.s.deliverCompensation(ctx, j.Args)
}

// Reserve a target version and queue its delivery atomically. No order,
// entitlement from a sale, or payment event is created by a service credit.
func (s *Service) Compensate(ctx context.Context, actor, order string, in CompensationInput) error {
	in.Reason = strings.TrimSpace(in.Reason)
	if !validSalesReason(in.Reason) || len(in.RequestID) < 8 || len(in.RequestID) > 128 ||
		strings.TrimSpace(in.RequestID) != in.RequestID || !validSalesReason(in.RequestID) ||
		(in.Days > 0) == (in.QuotaBytes > 0) || in.Days < 0 || in.Days > 365 ||
		in.QuotaBytes < 0 || in.QuotaBytes > 1<<40 || in.QuotaBytes%(1<<30) != 0 {
		return ErrInvalid
	}
	return s.pool.InTx(ctx, func(tx *sql.Tx) error {
		q := s.locked(tx)
		o, err := q.LockOrder(ctx, order)
		if err != nil {
			return err
		}
		if !o.SubscriptionID.Valid {
			return ErrConflict
		}
		sub, err := q.LockSubscription(ctx, o.SubscriptionID.String)
		if err != nil {
			return err
		}
		if err = s.adminAccess(ctx, tx, actor, o.OwnerID); err != nil {
			return err
		}
		var priorOrder, priorActor string
		prior := CompensationInput{RequestID: in.RequestID}
		err = tx.QueryRowContext(ctx, `SELECT order_id,actor_id,days,quota_bytes,reason FROM compensations WHERE request_id=$1`, in.RequestID).
			Scan(&priorOrder, &priorActor, &prior.Days, &prior.QuotaBytes, &prior.Reason)
		if err == nil {
			if priorOrder == order && priorActor == actor && prior == in {
				return nil
			}
			return ErrConflict
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		now := time.Now().UTC()
		eligible, err := s.compensationEligible(ctx, tx, o, sub, now)
		if err != nil {
			return err
		}
		if !eligible {
			return ErrDisabled
		}
		expires := sub.ExpiresAt.Time.UTC().AddDate(0, 0, in.Days)
		if expires.Year() > 9999 || sub.QuotaBytes > math.MaxInt64-in.QuotaBytes {
			return ErrInvalid
		}
		sub, err = q.ApplyIncrease(ctx, store.ApplyIncreaseParams{ID: sub.ID, IncrementBytes: in.QuotaBytes,
			NewExpiry: sql.NullTime{Valid: true, Time: expires}, LineSnapshot: sub.LineSnapshot})
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO compensations
   (request_id,order_id,subscription_id,actor_id,version,days,quota_bytes,reason,created_at)
   VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT DO NOTHING`,
			in.RequestID, o.ID, sub.ID, actor, sub.Version, in.Days, in.QuotaBytes, in.Reason, now.Unix())
		if err != nil {
			return err
		}
		if n, e := res.RowsAffected(); e != nil || n != 1 {
			return ErrConflict
		}
		if _, err = s.jobs.InsertTx(ctx, tx, compensationDelivery{Subscription: sub.ID, Version: sub.Version}, nil); err != nil {
			return err
		}
		return audit(ctx, tx, actor, order, "order.compensated", fmt.Sprintf("days=%d quota_bytes=%d %s", in.Days, in.QuotaBytes, in.Reason))
	})
}

// Replays send the same absolute target. A matching version and an unapplied
// credit must exist both before the network call and when committing locally.
func (s *Service) deliverCompensation(ctx context.Context, a compensationDelivery) error {
	q := store.New(s.pool)
	sub, err := q.FindSubscription(ctx, a.Subscription)
	if err != nil || sub.Version != a.Version || sub.DeliveredVersion >= a.Version {
		return err
	}
	// The target's expiry is immutable while this version is pending.
	// After that instant report "expired" and never reactivate it.
	if !sub.ExpiresAt.Valid || !time.Now().Before(sub.ExpiresAt.Time) {
		return nil
	}
	var lease *clientLease
	if sub.XuiDelivery {
		if !s.samePanel(sub.LineSnapshot, sub.AutoDelivery) {
			return river.JobSnooze(time.Minute)
		}
		lease, err = s.claimClient(ctx, sub.ID, false)
		if err != nil {
			return err
		}
		if lease == nil {
			return river.JobSnooze(15 * time.Second)
		}
		defer lease.release()
		sub, err = q.FindSubscription(ctx, a.Subscription)
		if err != nil || sub.Version != a.Version || sub.DeliveredVersion >= a.Version {
			return err
		}
	}
	var order string
	var active bool
	err = s.pool.QueryRowContext(ctx, `SELECT c.order_id,u.disabled_at IS NULL FROM compensations c
    JOIN subscriptions s ON s.id=c.subscription_id JOIN users u ON u.id=s.owner_id
    WHERE c.subscription_id=$1 AND c.version=$2 AND NOT c.applied`, sub.ID, a.Version).Scan(&order, &active)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !active || sub.Paused || sub.RefundHold || sub.UsageReview {
		return river.JobSnooze(time.Minute)
	}
	items, err := readyLines(sub.LineSnapshot)
	if err != nil {
		return err
	}
	var ready bool
	if sub.XuiDelivery {
		op, cancel := context.WithTimeout(ctx, 40*time.Second)
		defer cancel()
		ready, err = s.applyPanelTarget(op, sub, items, lease)
	} else {
		ready, err = s.ensureLines(ctx, sub, items)
	}
	if err != nil {
		return err
	}
	if !ready {
		return river.JobSnooze(time.Minute)
	}
	return s.pool.InTx(ctx, func(tx *sql.Tx) error {
		current, err := s.locked(tx).LockSubscription(ctx, sub.ID)
		if err != nil || current.Version != a.Version || current.DeliveredVersion >= a.Version {
			return err
		}
		if err = tx.QueryRowContext(ctx, s.pool.ForShare("SELECT disabled_at IS NULL FROM users WHERE id=$1"), current.OwnerID).Scan(&active); err != nil {
			return err
		}
		if current.Paused || current.RefundHold || current.UsageReview || !active {
			return river.JobSnooze(time.Minute)
		}
		if !time.Now().Before(current.ExpiresAt.Time) {
			return nil
		}
		res, err := tx.ExecContext(ctx, "UPDATE compensations SET applied=true WHERE subscription_id=$1 AND version=$2 AND NOT applied", sub.ID, a.Version)
		if err != nil {
			return err
		}
		if n, e := res.RowsAffected(); e != nil || n != 1 {
			return ErrConflict
		}
		if _, err = tx.ExecContext(ctx, "UPDATE subscriptions SET delivered_version=version,updated_at=CURRENT_TIMESTAMP WHERE id=$1", sub.ID); err != nil {
			return err
		}
		if err = audit(ctx, tx, "", order, "order.compensation_applied", ""); err != nil {
			return err
		}
		return inbox.Add(ctx, tx, sub.OwnerID, "order.compensated", order, sub.PlanName)
	})
}
