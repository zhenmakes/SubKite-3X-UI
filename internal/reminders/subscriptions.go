// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package reminders

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/store"
)

func eligible(s store.Subscription, now time.Time) bool {
	return !s.Paused && s.Version > 0 && s.DeliveredVersion == s.Version && s.ExpiresAt.Valid && s.ExpiresAt.Time.After(now)
}

func resetPending(s store.Subscription, now time.Time) bool {
	return s.MonthlyQuotaBytes > 0 && s.NextResetAt.Valid && !now.Before(s.NextResetAt.Time)
}

// Compute thresholds as ceil(quota * n / 10) without multiplying a large
// byte counter by 100. Bytes before the current month do not count.
func usageKind(s store.Subscription, total int64) string {
	quota, used := s.QuotaBytes-s.CycleBaseBytes, total-s.CycleBaseBytes
	switch {
	case quota <= 0 || used < 0:
		return ""
	case used >= quota:
		return "subscription.exhausted"
	case used >= quota-quota/10:
		return "subscription.usage_90"
	case used >= quota-quota/5:
		return "subscription.usage_80"
	default:
		return ""
	}
}

func usageBoundary(s store.Subscription) string {
	// A top-up changes the allowance. A period renewal changes only expiry.
	return fmt.Sprintf("%d/%d/%d", s.CycleBaseBytes, s.QuotaBytes, s.NextResetAt.Time.UnixMicro())
}

// Usage is called only for accepted, monotonic manual or remote samples,
// before replacing the previous trusted total. A jump emits the highest level.
func Usage(ctx context.Context, tx *sql.Tx, s store.Subscription, total int64, now time.Time) error {
	if !eligible(s, now) || resetPending(s, now) || total <= s.UsedBytes {
		return nil
	}
	kind := usageKind(s, total)
	if kind == "" || kind == usageKind(s, s.UsedBytes) {
		return nil
	}
	return Emit(ctx, tx, s.OwnerID, kind, s.ID, s.PlanName, usageBoundary(s), now)
}

func expiryKind(expiry, now time.Time) string {
	switch left := expiry.Sub(now); {
	case left <= 0:
		return ""
	case left <= 24*time.Hour:
		return "subscription.expiry_1"
	case left <= 3*24*time.Hour:
		return "subscription.expiry_3"
	case left <= 7*24*time.Hour:
		return "subscription.expiry_7"
	default:
		return ""
	}
}

func expiryBoundary(s store.Subscription) string {
	return strconv.FormatInt(s.ExpiresAt.Time.UnixMicro(), 10)
}

// Check only the nearest upcoming threshold after downtime. Page through
// candidates before locking each subscription, keeping SQLite's sole
// connection free and PostgreSQL lock lifetimes short.
func CheckExpiry(ctx context.Context, pool *db.DB, now time.Time) error {
	now = now.UTC()
	const batch = 64
	after := ""
	for {
		rows, err := pool.QueryContext(ctx, `SELECT s.id FROM subscriptions s JOIN users u ON s.owner_id=u.id
			WHERE NOT s.paused AND s.delivered_version=s.version AND s.expires_at>$1 AND s.expires_at<=$2
			AND s.id>$3 AND u.disabled_at IS NULL AND u.role='user'
			AND NOT EXISTS (SELECT 1 FROM reminder_events r WHERE r.owner_id=s.owner_id
				AND r.resource_id=s.id AND r.target_expiry=s.expires_at AND r.kind=CASE
					WHEN s.expires_at<=$4 THEN 'subscription.expiry_1'
					WHEN s.expires_at<=$5 THEN 'subscription.expiry_3'
					ELSE 'subscription.expiry_7' END)
			ORDER BY s.id LIMIT $6`,
			now, now.Add(7*24*time.Hour), after, now.Add(24*time.Hour), now.Add(3*24*time.Hour), batch)
		if err != nil {
			return err
		}
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range ids {
			if err := checkOne(ctx, pool, now, id); err != nil {
				return err
			}
		}
		if len(ids) < batch {
			return nil
		}
		after = ids[len(ids)-1]
	}
}

func checkOne(ctx context.Context, pool *db.DB, now time.Time, id string) error {
	return pool.InTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		var sub store.Subscription
		var err error
		if pool.SQLite() {
			sub, err = q.FindSubscription(ctx, id)
		} else {
			sub, err = q.LockSubscription(ctx, id)
		}
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil || !eligible(sub, now) {
			return err
		}
		kind := expiryKind(sub.ExpiresAt.Time, now)
		if kind == "" {
			return nil
		}
		return emit(ctx, tx, sub.OwnerID, kind, id, sub.PlanName, expiryBoundary(sub), now, sub.ExpiresAt)
	})
}

func Run(ctx context.Context, pool *db.DB) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for ctx.Err() == nil {
		if err := CheckExpiry(ctx, pool, time.Now()); err != nil && ctx.Err() == nil {
			slog.Warn("subscription expiry reminders deferred")
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
