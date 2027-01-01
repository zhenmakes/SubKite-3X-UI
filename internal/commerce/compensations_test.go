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
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/store"
	"subkite.local/subscriptions/internal/testdb"
)

func originalOrderID(t *testing.T, pool *db.DB, id string) string {
	t.Helper()
	var order string
	require.NoError(t, pool.QueryRowContext(t.Context(), "SELECT order_id FROM entitlements WHERE subscription_id=$1 AND version=1", id).Scan(&order))
	return order
}

func TestCompensationReplayAndDelivery(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, admin, sub := usageFixture(t, pool)
		order := originalOrderID(t, pool, sub.ID)
		in := CompensationInput{RequestID: rand.Text(), Reason: "  服务中断  ", QuotaBytes: 2 << 30}
		for _, bad := range []CompensationInput{
			{RequestID: rand.Text(), Days: 366, Reason: "超出上限"},
			{RequestID: rand.Text(), QuotaBytes: 33, Reason: "流量单位"},
			{RequestID: rand.Text(), QuotaBytes: 1025 << 30, Reason: "流量上限"},
			{RequestID: rand.Text(), QuotaBytes: 1 << 30, Days: 1, Reason: "重复选择"},
			{RequestID: rand.Text(), Reason: "未选择"},
			{RequestID: rand.Text(), Days: 1, Reason: "  "},
			{RequestID: "short", Days: 1, Reason: "错误编号"},
		} {
			require.ErrorIs(t, s.Compensate(ctx, admin, order, bad), ErrInvalid)
		}
		require.ErrorIs(t, s.Compensate(ctx, sub.OwnerID, order, in), sql.ErrNoRows)
		count(t, s, "orders", 1)
		results := make(chan error, 6)
		for i := 0; i < cap(results); i++ {
			go func() { results <- s.Compensate(ctx, admin, order, in) }()
		}
		for i := 0; i < cap(results); i++ {
			require.NoError(t, <-results)
		}
		count(t, s, "compensations", 1)
		count(t, s, "orders", 1)
		count(t, s, "entitlements", 1)
		count(t, s, "payment_events", 1)
		info, err := s.AfterSales(ctx, admin, order, true)
		require.NoError(t, err)
		require.False(t, info.CanCompensate)
		require.Len(t, info.Compensations, 1)
		require.Equal(t, "服务中断", info.Compensations[0].Reason)
		require.Equal(t, "pending", info.Compensations[0].State)
		other := in
		other.QuotaBytes = 1 << 30
		require.ErrorIs(t, s.Compensate(ctx, admin, order, other), ErrConflict)
		other.RequestID = rand.Text()
		require.ErrorIs(t, s.Compensate(ctx, admin, order, other), ErrDisabled)
		job := compensationDelivery{sub.ID, 2}
		_, err = s.Pause(ctx, admin, sub.ID, "维护暂停", true)
		require.NoError(t, err)
		require.Error(t, s.deliverCompensation(ctx, job))
		_, err = s.Pause(ctx, admin, sub.ID, "解除暂停", false)
		require.NoError(t, err)
		require.NoError(t, s.deliverCompensation(ctx, job))
		require.NoError(t, s.deliverCompensation(ctx, job))
		require.NoError(t, s.Compensate(ctx, admin, order, in))
		got, err := store.New(pool).FindSubscription(ctx, sub.ID)
		require.NoError(t, err)
		require.Equal(t, sub.QuotaBytes+in.QuotaBytes, got.QuotaBytes)
		require.Equal(t, sub.ExpiresAt, got.ExpiresAt)
		require.EqualValues(t, 2, got.DeliveredVersion)
		info, err = s.AfterSales(ctx, sub.OwnerID, order, false)
		require.NoError(t, err)
		require.False(t, info.CanCompensate)
		require.Len(t, info.Compensations, 1)
		require.Empty(t, info.Compensations[0].Reason)
		require.Equal(t, "applied", info.Compensations[0].State)
		var n int
		require.NoError(t, pool.QueryRowContext(ctx, `SELECT count(*) FROM audit_log WHERE subject=$1 AND action IN ('order.compensated','order.compensation_applied')`, order).Scan(&n))
		require.Equal(t, 2, n)
		execFixture(t, pool, "UPDATE subscriptions SET quota_bytes=$1 WHERE id=$2", int64(math.MaxInt64), sub.ID)
		require.ErrorIs(t, s.Compensate(ctx, admin, order, other), ErrInvalid)
	})
}

func TestCompensationMonthlyRenewal(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		c, id := monthlyClient(t, pool)
		order := originalOrderID(t, pool, id)
		sub := c.getSub(t, id)
		in := CompensationInput{RequestID: rand.Text(), Reason: "维护补时", Days: 8}
		require.NoError(t, c.Compensate(ctx, c.admin, order, in))
		job := compensationDelivery{id, 2}
		c.remote.loseResponse = true
		require.Error(t, c.deliverCompensation(ctx, job))
		require.NoError(t, c.deliverCompensation(ctx, job))
		require.NoError(t, c.deliverCompensation(ctx, job))
		require.True(t, c.getSub(t, id).ExpiresAt.Time.Equal(sub.ExpiresAt.Time.AddDate(0, 0, 8)))
		require.Equal(t, sub.ExpiresAt.Time.AddDate(0, 0, 8).UnixMilli(), c.remote.current.ExpiryMS)
		o, err := c.Create(ctx, Purchase{Owner: c.owner, Plan: "duo", Request: rand.Text(), Kind: "renew", Months: 3, Target: id})
		require.NoError(t, err)
		c.autoReceipt(t, o)()
		require.NoError(t, c.deliver(ctx, Deliver{Order: o.ID, Version: 3}))
		renewed := c.getSub(t, id)
		require.True(t, renewed.ExpiresAt.Time.Equal(monthBoundary(sub.CycleAnchorAt.Time, 6).AddDate(0, 0, 8)))
		require.EqualValues(t, 6, renewed.TermMonths)
		require.Equal(t, sub.NextResetAt, renewed.NextResetAt)
		in = CompensationInput{RequestID: rand.Text(), Reason: "维护补量", QuotaBytes: 1 << 30}
		require.NoError(t, c.Compensate(ctx, c.admin, o.ID, in))
		require.NoError(t, c.deliverCompensation(ctx, compensationDelivery{id, 4}))
		require.Equal(t, sub.QuotaBytes+in.QuotaBytes, c.remote.current.Quota)
		makeResetDue(t, pool, id)
		c.syncNow(t, id)
		c.syncNow(t, id)
		require.Equal(t, sub.MonthlyQuotaBytes, c.remote.current.Quota)
		require.NoError(t, c.deliverCompensation(ctx, job))
		require.Equal(t, sub.MonthlyQuotaBytes, c.remote.current.Quota)
	})
}

func TestCompensationWaitsForOpenCheckout(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, admin, sub := usageFixture(t, pool)
		order := originalOrderID(t, pool, sub.ID)
		renew, err := s.Create(ctx, Purchase{Owner: sub.OwnerID, Target: sub.ID, Plan: sub.PlanID, Kind: "renew", Request: rand.Text()})
		require.NoError(t, err)
		in := CompensationInput{RequestID: rand.Text(), Reason: "延长两天", Days: 2}
		info, err := s.AfterSales(ctx, admin, order, true)
		require.NoError(t, err)
		require.False(t, info.CanCompensate)
		require.ErrorIs(t, s.Compensate(ctx, admin, order, in), ErrDisabled)
		_, err = s.Cancel(ctx, renew.ID, sub.OwnerID)
		require.NoError(t, err)
		require.NoError(t, s.Compensate(ctx, admin, order, in))
	})
}

func TestCompensationExpiresWhileOffline(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		c, id := monthlyClient(t, pool)
		order := originalOrderID(t, pool, id)
		require.NoError(t, c.Compensate(ctx, c.admin, order, CompensationInput{RequestID: rand.Text(), Reason: "流量补偿", QuotaBytes: 1 << 30}))
		initial := len(c.remote.writes)
		execFixture(t, pool, "UPDATE subscriptions SET expires_at=$2 WHERE id=$1", id, time.Now().UTC().Add(-time.Hour))
		require.NoError(t, c.deliverCompensation(ctx, compensationDelivery{id, 2}))
		require.Len(t, c.remote.writes, initial)
		info, err := c.AfterSales(ctx, c.owner, order, false)
		require.NoError(t, err)
		require.Len(t, info.Compensations, 1)
		require.Equal(t, "expired", info.Compensations[0].State)
	})
}

func TestRefundNeedsConfirmedSuspension(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		c := autoFixture(t, pool)
		o := c.autoPurchase(t, "purchase", "")
		id := c.autoReceipt(t, o)().SubscriptionID.String
		require.NoError(t, c.deliver(ctx, Deliver{Order: o.ID, Version: 1}))
		c.syncNow(t, id)
		req := RefundInput{Action: "request", Reason: "未使用申请退款"}
		approve := RefundInput{Action: "approve", Revision: 1, Reason: "核对通过", ConfirmLive: true}
		require.NoError(t, c.ChangeRefund(ctx, c.owner, o.ID, false, req))
		pending, err := c.AfterSales(ctx, c.admin, o.ID, true)
		require.NoError(t, err)
		require.Equal(t, "syncing", pending.Refund.ApprovalBlock)
		self, err := c.AfterSales(ctx, c.owner, o.ID, false)
		require.NoError(t, err)
		require.Empty(t, self.Refund.ApprovalBlock)
		require.ErrorIs(t, c.ChangeRefund(ctx, c.admin, o.ID, true, approve), ErrConflict)
		original := c.remote.current
		c.remote.current.UUID = ""
		c.syncNow(t, id)
		require.True(t, c.getSub(t, id).XuiSyncPending)
		c.remote.current = original
		c.remote.missingStats = true
		c.syncNow(t, id)
		require.False(t, c.remote.current.Enabled)
		require.ErrorIs(t, c.ChangeRefund(ctx, c.admin, o.ID, true, approve), ErrConflict)
		c.remote.missingStats = false
		c.syncNow(t, id)
		pending, err = c.AfterSales(ctx, c.admin, o.ID, true)
		require.NoError(t, err)
		require.Empty(t, pending.Refund.ApprovalBlock)
		require.NoError(t, c.ChangeRefund(ctx, c.admin, o.ID, true, approve))
		job, err := c.claimRefund(ctx, time.Now())
		require.NoError(t, err)
		require.True(t, job.submit)
		// Inject a confirmed result locally. No payment network is contacted.
		require.NoError(t, c.finishRefund(ctx, job, "refunded"))
		info, err := c.AfterSales(ctx, c.owner, o.ID, false)
		require.NoError(t, err)
		require.Equal(t, "revoking", info.Refund.Access)
		c.syncNow(t, id)
		info, err = c.AfterSales(ctx, c.owner, o.ID, false)
		require.NoError(t, err)
		require.Equal(t, "revoked", info.Refund.Access)
		require.False(t, c.remote.current.Enabled)
		_, err = c.Pause(ctx, c.admin, id, "不应恢复", false)
		require.ErrorIs(t, err, ErrDisabled)
	})
}
