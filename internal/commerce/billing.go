// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"database/sql"
	"log/slog"
	"math"
	"time"

	"subkite.local/subscriptions/internal/store"
)

// Always compute from the first activation: Jan 31 -> Feb 28 -> Mar 31.
// AddDate alone would normalize Feb 31 into March.
func monthBoundary(anchor time.Time, months int) time.Time {
	a := anchor.UTC()
	m := a.Month() + time.Month(months)
	last := time.Date(a.Year(), m+1, 0, 0, 0, 0, 0, time.UTC)
	return time.Date(a.Year(), m, min(a.Day(), last.Day()), a.Hour(), a.Minute(), a.Second(), a.Nanosecond(), time.UTC)
}

func cycleIndex(anchor, now time.Time) int {
	a, n := anchor.UTC(), now.UTC()
	months := (n.Year()-a.Year())*12 + int(n.Month()) - int(a.Month())
	if monthBoundary(a, months).After(n) {
		months--
	}
	return max(0, months)
}

func resetDue(sub store.Subscription, now time.Time) bool {
	return !sub.RefundHold && sub.MonthlyQuotaBytes > 0 && sub.NextResetAt.Valid && !sub.NextResetAt.Time.After(now) &&
		sub.ExpiresAt.Valid && now.Before(sub.ExpiresAt.Time)
}

// The caller holds the subscription lock. Counters are lifetime totals, not
// per-cycle deltas. Freeze one baseline even if several months were missed.
// XUI callers also hold the client lease and have just read genuine usage.
func (s *Service) resetQuota(ctx context.Context, tx *sql.Tx, sub *store.Subscription, now time.Time) error {
	if !resetDue(*sub, now) {
		return nil
	}
	if !sub.CycleAnchorAt.Valid || sub.DeliveredVersion != sub.Version || sub.ResetPreviousQuota != 0 ||
		sub.UsedBytes > math.MaxInt64-sub.MonthlyQuotaBytes {
		return ErrConflict
	}
	next := monthBoundary(sub.CycleAnchorAt.Time, cycleIndex(sub.CycleAnchorAt.Time, now)+1)
	// A time compensation can extend service past the original final
	// boundary. Keep the monthly cadence independent of the exact end date.
	if !next.After(sub.NextResetAt.Time) {
		return ErrConflict
	}
	quota := sub.UsedBytes + sub.MonthlyQuotaBytes
	if sub.XuiDelivery {
		// Persist the old limit together with the new absolute target, so a
		// lost response can only replay this exact change.
		sub.ResetPreviousQuota = sub.QuotaBytes
		// Only depletion authorizes restoring access. An unrelated external
		// suspension between the read and the write must remain in effect.
		if err := requestSync(ctx, tx, sub.ID, sub.UsedBytes >= sub.QuotaBytes); err != nil {
			return err
		}
	} else {
		items, err := readyLines(sub.LineSnapshot)
		if err != nil {
			return err
		}
		if err = s.panel.ResetQuota(ctx, tx, lineTargets(*sub, items), quota); err != nil {
			return err
		}
	}
	sub.CycleBaseBytes, sub.QuotaBytes = sub.UsedBytes, quota
	sub.NextResetAt = sql.NullTime{Time: next, Valid: true}
	if _, err := tx.ExecContext(ctx, `UPDATE subscriptions SET cycle_base_bytes=$2,quota_bytes=$3,
		next_reset_at=$4,reset_previous_quota=$5,updated_at=CURRENT_TIMESTAMP WHERE id=$1`,
		sub.ID, sub.CycleBaseBytes, quota, next, sub.ResetPreviousQuota); err != nil {
		return err
	}
	return audit(ctx, tx, "", sub.ID, "subscription.quota_reset", "")
}

// RunMaintenance runs only with a worker. The local scheduler does not
// require a panel connection. Bad bindings must not starve later batches.
func (s *Service) RunMaintenance(ctx context.Context) {
	// Slow panel reads must not delay the independent local rollover queue.
	if s.xui != nil {
		done := make(chan struct{})
		go func() {
			defer close(done)
			tick := time.NewTicker(5 * time.Second)
			defer tick.Stop()
			for {
				s.syncDue(ctx)
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
				}
			}
		}()
		defer func() { <-done }()
	}
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	after := ""
	for {
		var err error
		after, err = s.resetLocalBatch(ctx, time.Now().UTC(), after)
		if err != nil && ctx.Err() == nil {
			slog.Warn("local quota reset pending retry")
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Service) resetLocalBatch(ctx context.Context, now time.Time, after string) (string, error) {
	const size = 64
	rows, err := s.pool.QueryContext(ctx, `SELECT id FROM subscriptions WHERE monthly_quota_bytes>0
		AND NOT xui_delivery AND NOT refund_hold AND delivered_version=version AND next_reset_at<=$1 AND expires_at>$1
		AND id>$2 ORDER BY id LIMIT $3`, now.UTC(), after, size)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return "", err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	var failed error
	for _, id := range ids {
		err := s.pool.InTx(ctx, func(tx *sql.Tx) error {
			sub, err := s.locked(tx).LockSubscription(ctx, id)
			if err != nil || sub.XuiDelivery || sub.DeliveredVersion != sub.Version {
				return err
			}
			return s.resetQuota(ctx, tx, &sub, now)
		})
		if err != nil {
			failed = err
		}
	}
	if len(ids) == size {
		return ids[len(ids)-1], failed
	}
	return "", failed
}
