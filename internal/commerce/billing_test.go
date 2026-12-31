// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/store"
	"subkite.local/subscriptions/internal/testdb"
)

func TestMonthBoundary(t *testing.T) {
	anchor := time.Date(2024, time.January, 31, 12, 30, 40, 123000, time.UTC)
	for months, date := range map[int]string{
		1: "2024-02-29", 2: "2024-03-31", 3: "2024-04-30", 6: "2024-07-31", 12: "2025-01-31", 13: "2025-02-28", 14: "2025-03-31",
	} {
		at := monthBoundary(anchor.In(time.FixedZone("offset", 12*3600)), months)
		require.Equal(t, date+"T12:30:40.000123Z", at.Format(time.RFC3339Nano))
		require.Equal(t, months-1, cycleIndex(anchor, at.Add(-time.Nanosecond)))
		require.Equal(t, months, cycleIndex(anchor, at))
	}
}

const quarterly = `[{"months":3,"priceMinor":"4800"}]`

func TestMonthlyLocalRollover(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, admin, original := reviewFixture(t, pool)
		execFixture(t, pool, "UPDATE plans SET periods=$1 WHERE id='duo'", quarterly)
		order, err := s.Create(ctx, Purchase{Owner: original.OwnerID, Plan: "duo", Request: rand.Text(), Kind: "purchase", Months: 3})
		require.NoError(t, err)
		grant := func(o store.Order, v int32) string {
			t.Helper()
			got, err := s.Grant(ctx, admin, o.ID, "测试周期", false)
			require.NoError(t, err)
			require.NoError(t, s.deliver(ctx, Deliver{Order: o.ID, Version: v}))
			return got.SubscriptionID.String
		}
		id := grant(order, 1)
		get := func() store.Subscription {
			t.Helper()
			sub, err := store.New(pool).FindSubscription(ctx, id)
			require.NoError(t, err)
			return sub
		}
		initial := get()
		require.EqualValues(t, 3, initial.TermMonths)
		anchor := initial.CycleAnchorAt.Time
		require.True(t, monthBoundary(anchor, 3).Equal(initial.ExpiresAt.Time))
		top, err := s.Create(ctx, Purchase{Owner: original.OwnerID, Plan: "duo", Request: rand.Text(), Kind: "topup", Target: id})
		require.NoError(t, err)
		grant(top, 2)
		require.Equal(t, initial.QuotaBytes+top.QuotaBytes, get().QuotaBytes)
		execFixture(t, pool, "UPDATE subscriptions SET used_bytes=135 WHERE id=$1", id)
		_, err = s.Pause(ctx, admin, id, "暂停测试", true)
		require.NoError(t, err)
		run := func(at time.Time) {
			t.Helper()
			_, err := s.resetLocalBatch(ctx, at, "")
			require.NoError(t, err)
		}
		run(initial.NextResetAt.Time.Add(-time.Second))
		require.Zero(t, get().CycleBaseBytes)
		// The worker returns after missing two boundaries. Pay one allowance.
		run(monthBoundary(anchor, 2))
		got := get()
		require.True(t, got.Paused)
		require.EqualValues(t, 135, got.CycleBaseBytes)
		require.EqualValues(t, 135, got.UsedBytes)
		require.Equal(t, 135+initial.QuotaBytes, got.QuotaBytes)
		require.True(t, got.NextResetAt.Time.Equal(initial.ExpiresAt.Time))
		require.EqualValues(t, 2, got.Version)
		run(monthBoundary(anchor, 2))
		run(initial.ExpiresAt.Time)
		require.Equal(t, got, get())
		var n int
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM audit_log WHERE action='subscription.quota_reset' AND subject=$1", id).Scan(&n))
		require.Equal(t, 1, n)
	})
}

func monthlyClient(t *testing.T, pool *db.DB) (testOrder, string) {
	t.Helper()
	c := autoFixture(t, pool)
	execFixture(t, pool, "UPDATE plans SET periods=$1 WHERE id='duo'", quarterly)
	o, err := c.Create(t.Context(), Purchase{Owner: c.owner, Plan: "duo", Request: rand.Text(), Kind: "purchase", Months: 3})
	require.NoError(t, err)
	id := c.autoReceipt(t, o)().SubscriptionID.String
	require.NoError(t, c.deliver(t.Context(), Deliver{Order: o.ID, Version: 1}))
	return c, id
}

// Move the first boundary into the past without sleeping or contacting a real panel.
func makeResetDue(t *testing.T, pool *db.DB, id string) {
	t.Helper()
	start := time.Now().UTC().AddDate(0, 0, -40).Truncate(time.Microsecond)
	execFixture(t, pool, "UPDATE subscriptions SET cycle_anchor_at=$2,next_reset_at=$3 WHERE id=$1", id, start, monthBoundary(start, 1))
}

func TestMonthlyTopupAtBoundary(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, admin, original := reviewFixture(t, pool)
		execFixture(t, pool, "UPDATE plans SET periods=$1 WHERE id='duo'", quarterly)
		o, err := s.Create(ctx, Purchase{Owner: original.OwnerID, Plan: "duo", Kind: "purchase", Request: rand.Text(), Months: 3})
		require.NoError(t, err)
		purchase, err := s.Grant(ctx, admin, o.ID, "开通套餐", false)
		require.NoError(t, err)
		require.NoError(t, s.deliver(ctx, Deliver{Order: o.ID, Version: 1}))
		id := purchase.SubscriptionID.String
		top, err := s.Create(ctx, Purchase{Owner: o.OwnerID, Plan: "duo", Kind: "topup", Target: id, Request: rand.Text()})
		require.NoError(t, err)
		execFixture(t, pool, "UPDATE subscriptions SET used_bytes=225 WHERE id=$1", id)
		makeResetDue(t, pool, id)
		_, err = s.Grant(ctx, admin, top.ID, "加购流量", false)
		require.NoError(t, err)
		require.NoError(t, s.deliver(ctx, Deliver{Order: top.ID, Version: 2}))
		_, err = s.resetLocalBatch(ctx, time.Now(), "")
		require.NoError(t, err)
		got, err := store.New(pool).FindSubscription(ctx, id)
		require.NoError(t, err)
		require.EqualValues(t, 225, got.CycleBaseBytes)
		require.Equal(t, o.QuotaBytes+top.QuotaBytes, got.QuotaBytes-got.CycleBaseBytes)
	})
}

func TestMonthlyXUIPaymentAtBoundary(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		c, id := monthlyClient(t, pool)
		top := c.autoPurchase(t, "topup", id)
		receive := c.autoReceipt(t, top)
		makeResetDue(t, pool, id)
		// A payment can settle before the panel has provided a trustworthy
		// counter. Keep the payment for review, without granting it twice.
		require.EqualValues(t, 1, receive().ReviewPending)
		c.syncNow(t, id)
		c.syncNow(t, id)
		require.EqualValues(t, 1, receive().ReviewPending)
		require.EqualValues(t, 1, c.getSub(t, id).Version)
		count(t, c.Service, "entitlements", 1)
		count(t, c.Service, "payment_reviews", 1)
	})
}

func TestMonthlyXUIRetry(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		c, id := monthlyClient(t, pool)
		initial := c.getSub(t, id)
		c.remote.usage = initial.QuotaBytes
		c.syncNow(t, id)
		require.False(t, c.remote.current.Enabled)
		o, err := c.Create(ctx, Purchase{Owner: c.owner, Plan: "duo", Request: rand.Text(), Kind: "renew", Months: 3, Target: id})
		require.NoError(t, err)
		c.autoReceipt(t, o)()
		require.NoError(t, c.deliver(ctx, Deliver{Order: o.ID, Version: 2}))
		require.False(t, c.remote.current.Enabled)
		require.True(t, c.remote.current.UpdateDisabled)
		require.Equal(t, initial.QuotaBytes, c.remote.current.Quota)
		require.Equal(t, monthBoundary(initial.CycleAnchorAt.Time, 6).UnixMilli(), c.remote.current.ExpiryMS)
		makeResetDue(t, pool, id)
		c.remote.missingStats = true
		c.syncNow(t, id)
		require.Zero(t, c.getSub(t, id).CycleBaseBytes)
		require.True(t, c.getSub(t, id).XuiSyncPending)
		c.remote.missingStats = false
		c.remote.usage += 75
		c.syncNow(t, id)
		pending := c.getSub(t, id)
		require.True(t, pending.XuiSyncPending)
		require.Equal(t, initial.QuotaBytes, pending.ResetPreviousQuota)
		require.Equal(t, c.remote.usage, pending.CycleBaseBytes)
		require.Equal(t, c.remote.usage+initial.QuotaBytes, pending.QuotaBytes)
		_, err = c.Issue(ctx, c.owner, id)
		require.ErrorIs(t, err, ErrDisabled)
		c.remote.loseResponse = true
		c.syncNow(t, id)
		require.Equal(t, pending.QuotaBytes, c.remote.current.Quota)
		require.True(t, c.getSub(t, id).XuiSyncPending)
		c.remote.usage += 43
		c.syncNow(t, id)
		got := c.getSub(t, id)
		require.True(t, c.remote.current.Enabled)
		require.True(t, c.remote.current.ForceApply)
		require.Equal(t, initial.QuotaBytes, c.remote.current.PreviousQuota)
		require.Equal(t, pending.CycleBaseBytes, got.CycleBaseBytes)
		require.Equal(t, pending.QuotaBytes, got.QuotaBytes)
		require.EqualValues(t, 43, got.UsedBytes-got.CycleBaseBytes)
		require.False(t, got.XuiSyncPending)
		require.Zero(t, got.ResetPreviousQuota)
		n := len(c.remote.writes)
		c.syncNow(t, id)
		require.Len(t, c.remote.writes, n)
	})
}

func TestMonthlyXUIExternalSuspension(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		c, id := monthlyClient(t, pool)
		top := c.autoPurchase(t, "topup", id)
		c.autoReceipt(t, top)()
		require.NoError(t, c.deliver(t.Context(), Deliver{Order: top.ID, Version: 2}))
		old := c.remote.current.Quota
		c.remote.usage = 250
		makeResetDue(t, pool, id)
		c.syncNow(t, id)
		target := c.getSub(t, id)
		require.Less(t, target.QuotaBytes, old)
		require.Equal(t, old, target.ResetPreviousQuota)
		c.remote.current.Enabled = false
		c.syncNow(t, id)
		require.False(t, c.remote.current.Enabled)
		require.True(t, c.getSub(t, id).XuiSyncPending)
		c.remote.current.Enabled = true
		c.syncNow(t, id)
		require.Equal(t, target.QuotaBytes, c.remote.current.Quota)
		require.False(t, c.getSub(t, id).XuiSyncPending)
	})
}

func TestMonthlyXUIRegression(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		c, id := monthlyClient(t, pool)
		c.remote.usage = 100
		c.syncNow(t, id)
		makeResetDue(t, pool, id)
		c.remote.usage = 80
		c.syncNow(t, id)
		got := c.getSub(t, id)
		require.True(t, got.UsageReview && got.Paused)
		require.Zero(t, got.CycleBaseBytes)
		require.False(t, c.remote.current.Enabled)
		c.remote.usage = 120
		c.syncNow(t, id)
		c.syncNow(t, id)
		got = c.getSub(t, id)
		require.EqualValues(t, 120, got.CycleBaseBytes)
		require.True(t, got.Paused && !got.UsageReview && !got.XuiSyncPending)
		require.False(t, c.remote.current.Enabled)
		require.Equal(t, got.QuotaBytes, c.remote.current.Quota)
	})
}
