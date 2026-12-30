// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"crypto/rand"
	"database/sql"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/lines"
	"subkite.local/subscriptions/internal/store"
	"subkite.local/subscriptions/internal/testdb"
)

func TestUsageCounters(t *testing.T) {
	items := []lines.Item{{Code: "LAB"}, {Code: "JP"}, {Code: "US"}}
	sample, err := usageCounters(items, []Counter{{"JP", "10"}, {"US", "0"}, {"LAB", "20"}})
	require.NoError(t, err)
	require.Equal(t, []Counter{{"LAB", "20"}, {"JP", "10"}, {"US", "0"}}, sample.ordered)
	require.Equal(t, int64(30), sample.total)
	for _, invalid := range []string{"", "-1", "-0", "+1", "00", "01", " 1", "1 ", "1.0", "1e3", "０", "9223372036854775808"} {
		_, err = usageCounters(items[:1], []Counter{{"LAB", invalid}})
		require.ErrorIs(t, err, ErrInvalid)
	}
	for _, counters := range [][]Counter{
		nil, {{"JP", "1"}}, {{"JP", "1"}, {"JP", "2"}}, {{"JP", "1"}, {"US", "1"}},
		{{"JP", "9223372036854775807"}, {"LAB", "1"}},
	} {
		_, err = usageCounters(items[:2], counters)
		require.ErrorIs(t, err, ErrInvalid)
	}
	_, _, err = sample.increase(store.Subscription{UsedBytes: math.MaxInt64 - 29}, items)
	require.ErrorIs(t, err, ErrInvalid)
	_, _, err = sample.increase(store.Subscription{UsageAt: sql.NullTime{Valid: true}, UsageSnapshot: "[]"}, items)
	require.ErrorIs(t, err, ErrConflict)
}

func usageFixture(t *testing.T, pool *db.DB) (*Service, string, store.Subscription) {
	t.Helper()
	ctx := t.Context()
	s, owner, _ := setup(t, pool)
	admin := uuid.NewString()
	execFixture(t, pool, "INSERT INTO users(id,email,password_hash,role) VALUES($1,'admin@example.test','locked','admin')", admin)
	execFixture(t, pool, "UPDATE plans SET quota_bytes=100,topup_bytes=50 WHERE id='duo'")
	o, err := s.Create(ctx, Purchase{Owner: owner, Plan: "duo", Kind: "purchase", Request: rand.Text()})
	require.NoError(t, err)
	o, err = s.payForTest(ctx, o.ID, owner)
	require.NoError(t, err)
	require.NoError(t, s.deliver(ctx, Deliver{Order: o.ID, Version: 1}))
	sub, err := store.New(pool).FindSubscription(ctx, o.SubscriptionID.String)
	require.NoError(t, err)
	return s, admin, sub
}

func usageInput(at time.Time, jp, us string) UsageInput {
	return UsageInput{RequestID: rand.Text(), Version: 1, ObservedAt: at,
		Counters: []Counter{{"US", us}, {"JP", jp}}, Reason: "演示用量核对"}
}

func TestUsageRegressionAndReplay(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, admin, sub := usageFixture(t, pool)
		execFixture(t, pool, "UPDATE subscriptions SET used_bytes=7 WHERE id=$1", sub.ID)
		start := time.Now().UTC().Add(-25 * time.Hour).Truncate(time.Microsecond)
		first := usageInput(start.In(time.FixedZone("test", 8*3600)).Add(789*time.Nanosecond), "20", "10")
		trusted, err := s.ReportUsage(ctx, admin, sub.ID, first)
		require.NoError(t, err)
		require.Equal(t, int64(37), trusted.UsedBytes)
		require.True(t, trusted.UsageAt.Valid && trusted.UsageAt.Time.Equal(start))
		require.True(t, trusted.UsageCheckedAt.Time.Equal(start))
		require.Equal(t, `[{"code":"JP","bytes":"20"},{"code":"US","bytes":"10"}]`, trusted.UsageSnapshot)

		// US decreased, even though the combined total increased.
		back := usageInput(start.Add(2*time.Minute), "50", "9")
		held, err := s.ReportUsage(ctx, admin, sub.ID, back)
		require.NoError(t, err)
		require.True(t, held.UsageReview)
		require.Equal(t, trusted.UsedBytes, held.UsedBytes)
		require.Equal(t, trusted.UsageAt, held.UsageAt)
		require.Equal(t, trusted.UsageSnapshot, held.UsageSnapshot)
		require.True(t, held.UsageCheckedAt.Time.Equal(back.ObservedAt))
		var delta int64
		var accepted bool
		require.NoError(t, pool.QueryRowContext(ctx, `SELECT accepted,delta_bytes FROM usage_reports
			WHERE subscription_id=$1 AND request_id=$2`, sub.ID, back.RequestID).Scan(&accepted, &delta))
		require.False(t, accepted)
		require.Zero(t, delta)
		for _, elapsed := range []time.Duration{time.Minute, 2 * time.Minute} {
			_, err = s.ReportUsage(ctx, admin, sub.ID, usageInput(start.Add(elapsed), "51", "12"))
			require.ErrorIs(t, err, ErrConflict)
		}
		// The next accepted delta is measured from the last trusted sample.
		next := usageInput(start.Add(3*time.Minute), "21", "11")
		resumed, err := s.ReportUsage(ctx, admin, sub.ID, next)
		require.NoError(t, err)
		require.False(t, resumed.UsageReview)
		require.Equal(t, int64(39), resumed.UsedBytes)
		require.True(t, resumed.UsageAt.Time.Equal(next.ObservedAt))
		first.ObservedAt = start
		first.Counters = []Counter{{"JP", "20"}, {"US", "10"}}
		for _, replay := range []UsageInput{first, back, next} {
			current, err := s.ReportUsage(ctx, admin, sub.ID, replay)
			require.NoError(t, err)
			require.Equal(t, resumed.UsedBytes, current.UsedBytes)
			require.False(t, current.UsageReview)
			require.Equal(t, resumed.UsageSnapshot, current.UsageSnapshot)
		}
		for _, change := range []func(*UsageInput){
			func(in *UsageInput) { in.Version++ },
			func(in *UsageInput) { in.Reason = "改动原因" },
			func(in *UsageInput) { in.ObservedAt = in.ObservedAt.Add(time.Microsecond) },
			func(in *UsageInput) { in.Counters = []Counter{{"JP", "23"}, {"US", "10"}} },
		} {
			changed := first
			change(&changed)
			_, err = s.ReportUsage(ctx, admin, sub.ID, changed)
			require.ErrorIs(t, err, ErrConflict)
		}
		count(t, s, "usage_reports", 3)
		var events int
		require.NoError(t, pool.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_log
			WHERE subject=$1 AND actor_id=$2 AND action='usage.regression' AND detail=$3`, sub.ID, admin, back.Reason).Scan(&events))
		require.Equal(t, 1, events)
	})
}

func TestUsageAccessAndState(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, admin, sub := usageFixture(t, pool)
		valid := usageInput(time.Now(), "1", "1")
		for _, change := range []func(*UsageInput){
			func(in *UsageInput) { in.RequestID = "short" },
			func(in *UsageInput) { in.RequestID = strings.Repeat("x", 129) },
			func(in *UsageInput) { in.RequestID = "control\x00id" },
			func(in *UsageInput) { in.ObservedAt = time.Time{} },
			func(in *UsageInput) { in.ObservedAt = time.Date(1, 1, 1, 0, 0, 0, 0, time.FixedZone("east", 3600)) },
			func(in *UsageInput) { in.ObservedAt = time.Now().Add(time.Minute) },
			func(in *UsageInput) { in.Counters = []Counter{{"US", "1"}} },
		} {
			invalid := valid
			change(&invalid)
			_, err := s.ReportUsage(ctx, admin, sub.ID, invalid)
			require.ErrorIs(t, err, ErrInvalid)
		}
		_, err := s.ReportUsage(ctx, sub.OwnerID, sub.ID, valid)
		require.ErrorIs(t, err, sql.ErrNoRows)
		execFixture(t, pool, "UPDATE users SET disabled_at=CURRENT_TIMESTAMP WHERE id=$1", admin)
		_, err = s.ReportUsage(ctx, admin, sub.ID, valid)
		require.ErrorIs(t, err, sql.ErrNoRows)
		execFixture(t, pool, "UPDATE users SET disabled_at=NULL WHERE id=$1", admin)
		execFixture(t, pool, "UPDATE users SET support_enabled=true WHERE id=$1", sub.OwnerID)
		_, err = s.ReportUsage(ctx, sub.OwnerID, sub.ID, valid)
		require.ErrorIs(t, err, sql.ErrNoRows)
		execFixture(t, pool, "UPDATE users SET support_enabled=false,disabled_at=CURRENT_TIMESTAMP WHERE id=$1", sub.OwnerID)
		_, err = s.ReportUsage(ctx, admin, sub.ID, valid)
		require.ErrorIs(t, err, ErrDisabled)
		execFixture(t, pool, "UPDATE users SET disabled_at=NULL WHERE id=$1", sub.OwnerID)
		items, err := lines.Decode(sub.LineSnapshot)
		require.NoError(t, err)
		items[0].Status = "failed"
		partial, err := lines.Encode(items)
		require.NoError(t, err)
		execFixture(t, pool, "UPDATE subscriptions SET line_snapshot=$1 WHERE id=$2", partial, sub.ID)
		_, err = s.ReportUsage(ctx, admin, sub.ID, valid)
		require.ErrorIs(t, err, ErrDisabled)
		execFixture(t, pool, "UPDATE subscriptions SET line_snapshot=$1 WHERE id=$2", sub.LineSnapshot, sub.ID)
		for _, query := range []string{
			"UPDATE subscriptions SET paused=true",
			"UPDATE subscriptions SET paused=false,delivered_version=0",
			"UPDATE subscriptions SET delivered_version=version,expires_at='2000-01-01 00:00:00+00:00'",
		} {
			execFixture(t, pool, query)
			_, err = s.ReportUsage(ctx, admin, sub.ID, valid)
			require.ErrorIs(t, err, ErrDisabled)
		}
		count(t, s, "usage_reports", 0)
	})
}

func TestUsageExhaustionAndTopup(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, admin, sub := usageFixture(t, pool)
		path, err := s.Issue(ctx, sub.OwnerID, sub.ID)
		require.NoError(t, err)
		token := strings.TrimPrefix(path, "/sub/")
		_, err = s.Download(ctx, token)
		require.NoError(t, err)
		start := time.Now().UTC().Add(-time.Minute)
		first := usageInput(start, "40", "60")
		exhausted, err := s.ReportUsage(ctx, admin, sub.ID, first)
		require.NoError(t, err)
		require.Equal(t, "exhausted", SubscriptionStatus(exhausted, time.Now()))
		_, err = s.Download(ctx, token)
		require.ErrorIs(t, err, sql.ErrNoRows)
		_, err = s.Issue(ctx, sub.OwnerID, sub.ID)
		require.ErrorIs(t, err, ErrDisabled)
		overage, err := s.ReportUsage(ctx, admin, sub.ID, usageInput(start.Add(time.Second), "41", "60"))
		require.NoError(t, err)
		require.Equal(t, int64(101), overage.UsedBytes)
		var notices int
		require.NoError(t, pool.QueryRowContext(ctx, `SELECT COUNT(*) FROM notifications
			WHERE kind='subscription.exhausted' AND owner_id=$1 AND resource_id=$2 AND label=$3`,
			sub.OwnerID, sub.ID, sub.PlanName).Scan(&notices))
		require.Equal(t, 1, notices)
		top, err := s.Create(ctx, Purchase{Owner: sub.OwnerID, Plan: sub.PlanID, Kind: "topup", Request: rand.Text(), Target: sub.ID})
		require.NoError(t, err)
		_, err = s.payForTest(ctx, top.ID, sub.OwnerID)
		require.NoError(t, err)
		next := usageInput(start.Add(2*time.Second), "41", "61")
		_, err = s.ReportUsage(ctx, admin, sub.ID, next)
		require.ErrorIs(t, err, ErrConflict)
		next.Version = 2
		_, err = s.ReportUsage(ctx, admin, sub.ID, next)
		require.ErrorIs(t, err, ErrDisabled)
		_, err = s.Download(ctx, token)
		require.ErrorIs(t, err, sql.ErrNoRows)
		require.NoError(t, s.deliver(ctx, Deliver{Order: top.ID, Version: 2}))
		replay, err := s.ReportUsage(ctx, admin, sub.ID, first)
		require.NoError(t, err)
		require.Equal(t, int32(2), replay.Version)
		require.Equal(t, int64(101), replay.UsedBytes)
		resumed, err := s.ReportUsage(ctx, admin, sub.ID, next)
		require.NoError(t, err)
		require.Equal(t, int64(150), resumed.QuotaBytes)
		require.Equal(t, int64(102), resumed.UsedBytes)
		require.Equal(t, sub.ExpiresAt, resumed.ExpiresAt)
		_, err = s.Download(ctx, token)
		require.NoError(t, err)
		count(t, s, "usage_reports", 3)
	})
}

func TestUsageRollbackAndConcurrency(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, admin, sub := usageFixture(t, pool)
		start := time.Now().UTC().Add(-time.Minute)
		input := usageInput(start, "60", "40")
		fail := "ALTER TABLE audit_log ADD CONSTRAINT reject_usage CHECK (action <> 'usage.accepted')"
		restore := "ALTER TABLE audit_log DROP CONSTRAINT reject_usage"
		if pool.SQLite() {
			fail = `CREATE TRIGGER reject_usage BEFORE INSERT ON audit_log WHEN NEW.action='usage.accepted'
				BEGIN SELECT RAISE(ABORT,'test failure'); END`
			restore = "DROP TRIGGER reject_usage"
		}
		execFixture(t, pool, fail)
		_, err := s.ReportUsage(ctx, admin, sub.ID, input)
		require.Error(t, err)
		execFixture(t, pool, restore)
		count(t, s, "usage_reports", 0)
		count(t, s, "notifications", 2) // payment and delivery only
		saved, err := store.New(pool).FindSubscription(ctx, sub.ID)
		require.NoError(t, err)
		require.Zero(t, saved.UsedBytes)
		require.Empty(t, saved.UsageSnapshot)
		require.False(t, saved.UsageAt.Valid || saved.UsageCheckedAt.Valid)
		const n = 10
		var errs [n]error
		var totals [n]int64
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() {
				got, err := s.ReportUsage(ctx, admin, sub.ID, input)
				totals[i], errs[i] = got.UsedBytes, err
			})
		}
		wg.Wait()
		for i := range n {
			require.NoError(t, errs[i])
			require.Equal(t, int64(100), totals[i])
		}
		count(t, s, "usage_reports", 1)
		count(t, s, "notifications", 3)
		// Distinct keys at the same instant compete for a single update.
		for i := range 2 {
			wg.Go(func() {
				_, errs[i] = s.ReportUsage(ctx, admin, sub.ID, usageInput(start.Add(time.Second), "61", "40"))
			})
		}
		wg.Wait()
		if errs[0] != nil {
			errs[0], errs[1] = errs[1], errs[0]
		}
		require.NoError(t, errs[0])
		require.ErrorIs(t, errs[1], ErrConflict)
		count(t, s, "usage_reports", 2)
		count(t, s, "notifications", 3)
		var events int
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_log WHERE action='usage.accepted'").Scan(&events))
		require.Equal(t, 2, events)
	})
}
