// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"crypto/rand"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/store"
	"subkite.local/subscriptions/internal/testdb"
)

func refundInput(action string, revision int) RefundInput {
	return RefundInput{Action: action, Revision: revision, Reason: "售后核对记录"}
}

func requireRefundState(t *testing.T, s *Service, o store.Order, state, access string) int {
	t.Helper()
	after, err := s.AfterSales(t.Context(), o.OwnerID, o.ID, false)
	require.NoError(t, err)
	require.False(t, after.CanRequestRefund)
	require.False(t, after.CanCompensate)
	require.NotNil(t, after.Refund)
	require.Equal(t, state, after.Refund.State)
	require.Equal(t, access, after.Refund.Access)
	require.Empty(t, after.Refund.Reason)
	require.Equal(t, o.AmountMinor, after.Refund.AmountMinor)
	require.Equal(t, o.Currency, after.Refund.Currency)
	return after.Refund.Revision
}

func runRefund(t *testing.T, s *Service, expected bool) {
	t.Helper()
	processed, err := s.processRefund(t.Context())
	require.NoError(t, err)
	require.Equal(t, expected, processed)
}

func TestRefundFreezesThenRevokesDeliveredSubscription(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, admin, o, g := paidAlipayFixture(t, pool)
		subID := o.SubscriptionID.String
		require.NoError(t, s.deliver(ctx, Deliver{Order: o.ID, Version: 1}))
		path, err := s.Issue(ctx, o.OwnerID, subID)
		require.NoError(t, err)
		token := strings.TrimPrefix(path, "/sub/")
		before, err := s.Download(ctx, token)
		require.NoError(t, err)
		detail, err := s.AfterSales(ctx, o.OwnerID, o.ID, false)
		require.NoError(t, err)
		require.True(t, detail.CanRequestRefund)
		require.Nil(t, detail.Refund)
		_, err = s.AfterSales(ctx, admin, o.ID, false)
		require.ErrorIs(t, err, sql.ErrNoRows)
		req := refundInput("request", 0)
		require.ErrorIs(t, s.ChangeRefund(ctx, admin, o.ID, false, req), sql.ErrNoRows)
		require.NoError(t, s.ChangeRefund(ctx, o.OwnerID, o.ID, false, req))
		require.ErrorIs(t, s.ChangeRefund(ctx, o.OwnerID, o.ID, false, req), ErrConflict)
		revision := requireRefundState(t, s, o, "requested", "frozen")
		detail, err = s.AfterSales(ctx, admin, o.ID, true)
		require.NoError(t, err)
		require.Equal(t, req.Reason, detail.Refund.Reason)
		require.False(t, detail.CanCompensate)
		_, err = s.Download(ctx, token)
		require.ErrorIs(t, err, sql.ErrNoRows)
		_, err = s.Pause(ctx, admin, subID, "尝试提前恢复", false)
		require.ErrorIs(t, err, ErrDisabled)
		approval := refundInput("approve", revision)
		require.ErrorIs(t, s.ChangeRefund(ctx, o.OwnerID, o.ID, false, approval), ErrDisabled)
		require.ErrorIs(t, s.ChangeRefund(ctx, o.OwnerID, o.ID, true, approval), sql.ErrNoRows)
		runRefund(t, s, false)
		require.NoError(t, s.ChangeRefund(ctx, admin, o.ID, true, approval))
		require.ErrorIs(t, s.ChangeRefund(ctx, admin, o.ID, true, approval), ErrConflict)
		revision = requireRefundState(t, s, o, "approved", "frozen")
		require.ErrorIs(t, s.ChangeRefund(ctx, admin, o.ID, true, refundInput("reject", revision)), ErrConflict)
		require.Zero(t, g.submits)
		runRefund(t, s, true)
		runRefund(t, s, false)
		require.Equal(t, 1, g.submits)
		require.Equal(t, 1, g.lookups)
		requireRefundState(t, s, o, "refunded", "revoked")
		checkNotifications(t, pool, o, "payment.applied", "delivery.delivered", "subscription.link", "refund.requested", "refund.refunded")

		sub, err := store.New(pool).FindSubscription(ctx, subID)
		require.NoError(t, err)
		require.True(t, sub.Paused && sub.RefundHold)
		require.Empty(t, sub.LinkHash)
		require.Equal(t, before.LinkRevision+1, sub.LinkRevision)
		_, err = s.Download(ctx, token)
		require.ErrorIs(t, err, sql.ErrNoRows)
		_, err = s.Pause(ctx, admin, subID, "尝试恢复退款订阅", false)
		require.ErrorIs(t, err, ErrDisabled)
		_, err = s.Issue(ctx, o.OwnerID, subID)
		require.ErrorIs(t, err, ErrDisabled)
		_, err = s.Create(ctx, Purchase{Owner: o.OwnerID, Target: subID, Kind: "renew", Plan: o.PlanID, Request: rand.Text()})
		require.ErrorIs(t, err, ErrDisabled)
		_, err = s.Grant(ctx, admin, o.ID, "尝试重复开通", false)
		require.ErrorIs(t, err, ErrConflict)
		err = s.Compensate(ctx, admin, o.ID, CompensationInput{RequestID: rand.Text(), Days: 1, Reason: "尝试退款后补偿"})
		require.ErrorIs(t, err, ErrDisabled)
		count(t, s, "compensations", 0)
		count(t, s, "payment_events", 1)
		count(t, s, "order_refunds", 1)
	})
}

func TestRefundLiveApprovalMatchesOriginalPayment(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, admin, o, g := signedSaleFixture(t, pool, true)
		require.NoError(t, s.ChangeRefund(ctx, admin, o.ID, true, refundInput("request", 0)))
		approve := refundInput("approve", 1)
		require.ErrorIs(t, s.ChangeRefund(ctx, admin, o.ID, true, approve), ErrDisabled)
		requireRefundState(t, s, o, "requested", "frozen")
		runRefund(t, s, false)
		approve.ConfirmLive = true
		require.NoError(t, s.ChangeRefund(ctx, admin, o.ID, true, approve))
		runRefund(t, s, true)
		requireRefundState(t, s, o, "refunded", "revoked")
		require.Equal(t, 1, g.submits)
		require.Equal(t, 1, g.lookups)
		// A delivery queued before the refund may still arrive afterwards.
		require.NoError(t, s.deliver(ctx, Deliver{Order: o.ID, Version: 1}))
		require.Empty(t, s.panel.(*panelRecorder).calls)
		_, err := s.Retry(ctx, admin, o.ID, "尝试重试交付")
		require.ErrorIs(t, err, ErrConflict)
	})
}

func approvedRefund(t *testing.T, pool *db.DB) (*Service, string, store.Order, *refundSandbox) {
	t.Helper()
	s, admin, o, g := paidAlipayFixture(t, pool)
	require.NoError(t, s.ChangeRefund(t.Context(), o.OwnerID, o.ID, false, refundInput("request", 0)))
	require.NoError(t, s.ChangeRefund(t.Context(), admin, o.ID, true, refundInput("approve", 1)))
	return s, admin, o, g
}

func TestRefundRetriesOnlyBeforeSubmission(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, _, o, g := approvedRefund(t, pool)
		g.fault = "preflight_timeout"
		runRefund(t, s, true)
		require.Zero(t, g.submits)
		requireRefundState(t, s, o, "approved", "frozen")
		execFixture(t, pool, "UPDATE order_refunds SET next_at=1 WHERE order_id=$1", o.ID)
		g.fault = ""
		runRefund(t, s, true)
		require.Equal(t, 1, g.submits)
		requireRefundState(t, s, o, "refunded", "revoked")
	})
}

func TestRefundUsageChangedAfterApproval(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, _, o, g := approvedRefund(t, pool)
		execFixture(t, pool, "UPDATE subscriptions SET used_bytes=1 WHERE id=$1", o.SubscriptionID.String)
		for range 3 {
			execFixture(t, pool, "UPDATE order_refunds SET next_at=1 WHERE order_id=$1", o.ID)
			runRefund(t, s, true)
		}
		require.Zero(t, g.submits)
		require.Zero(t, g.lookups)
		requireRefundState(t, s, o, "failed", "unchanged")
	})
}

func TestRefundTimeoutSurvivesRestart(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, _, o, g := approvedRefund(t, pool)
		g.timeout = true
		runRefund(t, s, true)
		require.Equal(t, 1, g.submits)
		require.Zero(t, g.lookups)
		requireRefundState(t, s, o, "verifying", "frozen")
		var request string
		require.NoError(t, pool.QueryRowContext(t.Context(), "SELECT request_id FROM order_refunds WHERE order_id=$1", o.ID).Scan(&request))
		require.Equal(t, request, g.request)
		restarted, err := New(pool, s.panel, s.key, false)
		require.NoError(t, err)
		runRefund(t, restarted, false)
		execFixture(t, pool, "UPDATE order_refunds SET next_at=1 WHERE order_id=$1", o.ID)
		runRefund(t, restarted, true)
		requireRefundState(t, restarted, o, "refunded", "revoked")
		require.Equal(t, 1, g.submits)
		require.Equal(t, 1, g.lookups)
	})
}

func TestRefundWritebackRollbackCannotResubmit(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, _, o, g := approvedRefund(t, pool)
		fail := "ALTER TABLE audit_log ADD CONSTRAINT fail_refund CHECK (action <> 'refund.refunded')"
		restore := "ALTER TABLE audit_log DROP CONSTRAINT fail_refund"
		if pool.SQLite() {
			fail = "CREATE TRIGGER fail_refund BEFORE INSERT ON audit_log WHEN NEW.action='refund.refunded' BEGIN SELECT RAISE(ABORT,'test failure'); END"
			restore = "DROP TRIGGER fail_refund"
		}
		execFixture(t, pool, fail)
		processed, err := s.processRefund(t.Context())
		require.True(t, processed)
		require.Error(t, err)
		execFixture(t, pool, restore)
		requireRefundState(t, s, o, "processing", "frozen")
		checkNotifications(t, pool, o, "payment.applied", "refund.requested")
		require.Equal(t, 1, g.submits)
		require.Equal(t, 1, g.lookups)
		// A new worker must wait for the claim to expire, then look up
		// the same request even if no verification retry was persisted.
		restarted, err := New(pool, s.panel, s.key, false)
		require.NoError(t, err)
		runRefund(t, restarted, false)
		execFixture(t, pool, "UPDATE order_refunds SET next_at=1 WHERE order_id=$1", o.ID)
		runRefund(t, restarted, true)
		requireRefundState(t, restarted, o, "refunded", "revoked")
		checkNotifications(t, pool, o, "payment.applied", "refund.requested", "refund.refunded")
		require.Equal(t, 1, g.submits)
		require.Equal(t, 2, g.lookups)
	})
}

func TestRefundUnknownRequiresOperatorLookup(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, admin, o, g := approvedRefund(t, pool)
		g.fault = "unknown"
		for range 6 {
			runRefund(t, s, true)
			requireRefundState(t, s, o, "verifying", "frozen")
			execFixture(t, pool, "UPDATE order_refunds SET next_at=1 WHERE order_id=$1", o.ID)
		}
		runRefund(t, s, true)
		revision := requireRefundState(t, s, o, "attention", "frozen")
		runRefund(t, s, false)
		for _, action := range []string{"request", "approve", "reject"} {
			require.ErrorIs(t, s.ChangeRefund(ctx, admin, o.ID, true, refundInput(action, revision)), ErrConflict)
		}
		check := refundInput("check", revision)
		require.ErrorIs(t, s.ChangeRefund(ctx, o.OwnerID, o.ID, false, check), ErrDisabled)
		require.NoError(t, s.ChangeRefund(ctx, admin, o.ID, true, check))
		require.ErrorIs(t, s.ChangeRefund(ctx, admin, o.ID, true, check), ErrConflict)
		requireRefundState(t, s, o, "verifying", "frozen")
		g.fault = ""
		runRefund(t, s, true)
		requireRefundState(t, s, o, "refunded", "revoked")
		require.Equal(t, 1, g.submits)
		require.Equal(t, 8, g.lookups)
	})
}

func TestRefundRejectRestoresPendingDelivery(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, admin, o, g := paidAlipayFixture(t, pool)
		job := Deliver{Order: o.ID, Version: 1}
		require.NoError(t, s.ChangeRefund(ctx, o.OwnerID, o.ID, false, refundInput("request", 0)))
		require.NoError(t, s.deliver(ctx, job))
		require.Empty(t, s.panel.(*panelRecorder).calls)
		count(t, s, "river_job", 1)
		reject := refundInput("reject", 1)
		require.NoError(t, s.ChangeRefund(ctx, admin, o.ID, true, reject))
		require.ErrorIs(t, s.ChangeRefund(ctx, admin, o.ID, true, reject), ErrConflict)
		requireRefundState(t, s, o, "rejected", "unchanged")
		count(t, s, "river_job", 2)
		require.NoError(t, s.deliver(ctx, job))
		sub, err := store.New(pool).FindSubscription(ctx, o.SubscriptionID.String)
		require.NoError(t, err)
		require.False(t, sub.Paused)
		require.False(t, sub.RefundHold)
		require.Equal(t, sub.Version, sub.DeliveredVersion)
		checkNotifications(t, pool, o, "payment.applied", "refund.requested", "refund.rejected", "delivery.delivered")
		runRefund(t, s, false)
		require.Zero(t, g.submits)
		require.Zero(t, g.lookups)
	})
}

func TestRefundRejectRetainsPreviousSuspension(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, admin, o, _ := paidAlipayFixture(t, pool)
		_, err := s.Pause(ctx, admin, o.SubscriptionID.String, "人工暂停", true)
		require.NoError(t, err)
		require.NoError(t, s.ChangeRefund(ctx, o.OwnerID, o.ID, false, refundInput("request", 0)))
		require.NoError(t, s.ChangeRefund(ctx, admin, o.ID, true, refundInput("reject", 1)))
		sub, err := store.New(pool).FindSubscription(ctx, o.SubscriptionID.String)
		require.NoError(t, err)
		require.True(t, sub.Paused)
		require.False(t, sub.RefundHold)
	})
}

func TestRefundRequiresUnusedPurchaseWithoutOpenRenewal(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, admin, o, g := paidAlipayFixture(t, pool)
		require.NoError(t, s.deliver(ctx, Deliver{Order: o.ID, Version: 1}))
		subID := o.SubscriptionID.String
		req := refundInput("request", 0)
		renew, err := s.Create(ctx, Purchase{Owner: o.OwnerID, Target: subID, Kind: "renew", Plan: o.PlanID, Request: rand.Text()})
		require.NoError(t, err)
		after, err := s.AfterSales(ctx, o.OwnerID, o.ID, false)
		require.NoError(t, err)
		require.False(t, after.CanRequestRefund)
		require.ErrorIs(t, s.ChangeRefund(ctx, o.OwnerID, o.ID, false, req), ErrDisabled)
		_, err = s.Cancel(ctx, renew.ID, o.OwnerID)
		require.NoError(t, err)
		require.NoError(t, s.ChangeRefund(ctx, o.OwnerID, o.ID, false, req))
		// A late meter reading must be rechecked at approval.
		execFixture(t, pool, "UPDATE subscriptions SET used_bytes=1 WHERE id=$1", subID)
		require.ErrorIs(t, s.ChangeRefund(ctx, admin, o.ID, true, refundInput("approve", 1)), ErrDisabled)
		requireRefundState(t, s, o, "requested", "frozen")
		runRefund(t, s, false)
		require.Zero(t, g.submits)
	})
}

func TestRefundConcurrentClaimAndStaleResult(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, _, o, g := approvedRefund(t, pool)
		now := time.Now()
		type claim struct {
			job refundJob
			err error
		}
		claims := make(chan claim, 2)
		for range cap(claims) {
			go func() {
				j, err := s.claimRefund(ctx, now)
				claims <- claim{j, err}
			}()
		}
		one, two := <-claims, <-claims
		if one.err != nil {
			one, two = two, one
		}
		require.NoError(t, one.err)
		require.ErrorIs(t, two.err, sql.ErrNoRows)
		require.True(t, one.job.submit)
		state, err := s.refundAlipay(ctx, one.job.refundTrade, true)
		require.NoError(t, err)
		require.Equal(t, "refunded", state)
		// A delayed response cannot commit after a new worker owns the job.
		retry, err := s.claimRefund(ctx, now.Add(2*time.Minute))
		require.NoError(t, err)
		require.False(t, retry.submit)
		require.Equal(t, one.job.refundTrade, retry.refundTrade)
		require.NoError(t, s.finishRefund(ctx, one.job, state))
		requireRefundState(t, s, o, "processing", "frozen")
		checkNotifications(t, pool, o, "payment.applied", "refund.requested")
		state, err = s.refundAlipay(ctx, retry.refundTrade, retry.submit)
		require.NoError(t, err)
		require.NoError(t, s.finishRefund(ctx, retry, state))
		requireRefundState(t, s, o, "refunded", "revoked")
		require.Equal(t, 1, g.submits)
		require.Equal(t, 2, g.lookups)
	})
}
