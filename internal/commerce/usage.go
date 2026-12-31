// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	"subkite.local/subscriptions/internal/inbox"
	"subkite.local/subscriptions/internal/lines"
	"subkite.local/subscriptions/internal/store"
)

type Counter struct {
	Code  string `json:"code"`
	Bytes string `json:"bytes"`
}

type UsageInput struct {
	RequestID  string
	Version    int
	ObservedAt time.Time
	Counters   []Counter
	Reason     string
}

type usageSample struct {
	ordered []Counter
	values  []int64
	total   int64
}

// Order both incoming and stored counters by the subscription's frozen
// line set. Clients may report in any order but must include each line once.
func usageCounters(items []lines.Item, counters []Counter) (usageSample, error) {
	if len(counters) != len(items) || len(counters) == 0 {
		return usageSample{}, ErrInvalid
	}
	byCode := make(map[string]string, len(counters))
	for _, c := range counters {
		if _, exists := byCode[c.Code]; exists {
			return usageSample{}, ErrInvalid
		}
		byCode[c.Code] = c.Bytes
	}
	var sample usageSample
	for _, item := range items {
		raw := byCode[item.Code]
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 || strconv.FormatInt(n, 10) != raw || n > math.MaxInt64-sample.total {
			return usageSample{}, ErrInvalid
		}
		sample.ordered = append(sample.ordered, Counter{Code: item.Code, Bytes: raw})
		sample.values = append(sample.values, n)
		sample.total += n
	}
	return sample, nil
}

// A single regression invalidates the entire batch, even if another line
// increased by more. The next report still uses the last trusted counters.
func (sample usageSample) increase(sub store.Subscription, items []lines.Item) (delta int64, accepted bool, err error) {
	delta = sample.total
	if sub.UsageAt.Valid {
		var counters []Counter
		if json.Unmarshal([]byte(sub.UsageSnapshot), &counters) != nil {
			return 0, false, ErrConflict
		}
		prior, err := usageCounters(items, counters)
		if err != nil || prior.total > sub.UsedBytes {
			return 0, false, ErrConflict
		}
		for i, n := range sample.values {
			if n < prior.values[i] {
				return 0, false, nil
			}
		}
		delta -= prior.total
	} else if sub.UsageSnapshot != "" {
		return 0, false, ErrConflict
	}
	// Existing subscriptions can have billable usage before their first
	// per-line report. Never replace that historical base with the new sum.
	if delta > math.MaxInt64-sub.UsedBytes {
		return 0, false, ErrInvalid
	}
	return delta, true, nil
}

// Acquire both account locks in a stable order, compatible with the
// notification and audit foreign keys. The actor may own the subscription.
func (s *Service) adminAccess(ctx context.Context, tx *sql.Tx, actor, owner string) error {
	rows, err := tx.QueryContext(ctx, s.pool.ForNoKeyUpdate(`SELECT id,role,disabled_at IS NULL
		FROM users WHERE id=$1 OR id=$2 ORDER BY id`), actor, owner)
	if err != nil {
		return err
	}
	defer rows.Close()
	var admin, ownerActive bool
	for rows.Next() {
		var id, role string
		var enabled bool
		if err := rows.Scan(&id, &role, &enabled); err != nil {
			return err
		}
		if id == actor {
			admin = role == "admin" && enabled
		}
		if id == owner {
			ownerActive = enabled
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !admin {
		return sql.ErrNoRows
	}
	if !ownerActive {
		return ErrDisabled
	}
	return nil
}

func (in UsageInput) replay(ctx context.Context, tx *sql.Tx, id, snapshot string) (bool, error) {
	var version int
	var at time.Time
	var counters, reason string
	err := tx.QueryRowContext(ctx, `SELECT version,observed_at,counters,reason FROM usage_reports
		WHERE subscription_id=$1 AND request_id=$2`, id, in.RequestID).Scan(&version, &at, &counters, &reason)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if version != in.Version || !at.Equal(in.ObservedAt) || counters != snapshot || reason != in.Reason {
		return false, ErrConflict
	}
	return true, nil
}

func (s *Service) ReportUsage(ctx context.Context, actor, id string, input UsageInput) (store.Subscription, error) {
	input.ObservedAt = input.ObservedAt.UTC().Truncate(time.Microsecond)
	if len(input.RequestID) < 8 || len(input.RequestID) > 128 || strings.TrimSpace(input.RequestID) == "" ||
		input.Version < 1 || input.Version > math.MaxInt32 || !input.ObservedAt.After(time.Time{}) ||
		input.ObservedAt.After(time.Now().UTC().Add(30*time.Second)) {
		return store.Subscription{}, ErrInvalid
	}
	for _, r := range input.RequestID {
		if r < ' ' || r > '~' {
			return store.Subscription{}, ErrInvalid
		}
	}
	var sub store.Subscription
	err := s.pool.InTx(ctx, func(tx *sql.Tx) error {
		q := s.locked(tx)
		var err error
		sub, err = q.LockSubscription(ctx, id)
		if err != nil {
			return err
		}
		if err = s.adminAccess(ctx, tx, actor, sub.OwnerID); err != nil {
			return err
		}
		if sub.XuiDelivery {
			return ErrDisabled
		}
		items, err := lines.Decode(sub.LineSnapshot)
		if err != nil {
			return ErrDisabled
		}
		sample, err := usageCounters(items, input.Counters)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(sample.ordered)
		if err != nil {
			return err
		}
		snapshot := string(raw)
		// A retry returns the current state even after a later sample or top-up.
		if replay, err := input.replay(ctx, tx, id, snapshot); err != nil || replay {
			return err
		}
		if int(sub.Version) != input.Version {
			return ErrConflict
		}
		now := time.Now().UTC()
		status := SubscriptionStatus(sub, now)
		if sub.DeliveredVersion != sub.Version || (status != "active" && status != "exhausted") {
			return ErrDisabled
		}
		for _, item := range items {
			if item.Status != "ready" {
				return ErrDisabled
			}
		}
		if (sub.UsageCheckedAt.Valid && !input.ObservedAt.After(sub.UsageCheckedAt.Time)) ||
			(sub.UsageAt.Valid && !input.ObservedAt.After(sub.UsageAt.Time)) {
			return ErrConflict
		}
		if sub.MonthlyQuotaBytes > 0 {
			if input.ObservedAt.Before(monthBoundary(sub.CycleAnchorAt.Time, cycleIndex(sub.CycleAnchorAt.Time, now))) {
				return ErrConflict
			}
			if err = s.resetQuota(ctx, tx, &sub, now); err != nil {
				return err
			}
		}
		delta, accepted, err := sample.increase(sub, items)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO usage_reports
			(subscription_id,request_id,version,observed_at,counters,accepted,delta_bytes,reason)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, input.RequestID, input.Version, input.ObservedAt,
			snapshot, accepted, delta, input.Reason)
		if err != nil {
			return err
		}
		action := "usage.regression"
		if accepted {
			action = "usage.accepted"
			_, err = tx.ExecContext(ctx, `UPDATE subscriptions SET used_bytes=$2,usage_snapshot=$3,
				usage_at=$4,usage_checked_at=$4,usage_review=false,updated_at=CURRENT_TIMESTAMP WHERE id=$1`,
				id, sub.UsedBytes+delta, snapshot, input.ObservedAt)
		} else {
			_, err = tx.ExecContext(ctx, `UPDATE subscriptions SET usage_checked_at=$2,usage_review=true WHERE id=$1`,
				id, input.ObservedAt)
		}
		if err != nil {
			return err
		}
		if sub.UsedBytes < sub.QuotaBytes && sub.UsedBytes+delta >= sub.QuotaBytes {
			if err = inbox.Add(ctx, tx, sub.OwnerID, "subscription.exhausted", id, sub.PlanName); err != nil {
				return err
			}
		}
		if err = audit(ctx, tx, actor, id, action, input.Reason); err != nil {
			return err
		}
		sub, err = q.FindSubscription(ctx, id)
		return err
	})
	if err != nil {
		return store.Subscription{}, err
	}
	return sub, nil
}
