// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/store"
	"subkite.local/subscriptions/internal/testdb"
)

func reviewFixture(t *testing.T, pool *db.DB) (*Service, string, store.Order) {
	t.Helper()
	s, owner, _ := setup(t, pool)
	admin := uuid.NewString()
	execFixture(t, pool, "INSERT INTO users(id,email,password_hash,role) VALUES($1,'admin@example.test','locked','admin')", admin)
	o, err := s.Create(t.Context(), Purchase{Owner: owner, Kind: "purchase", Plan: "duo", Request: rand.Text()})
	require.NoError(t, err)
	return s, admin, o
}

func reviewReceipt(o store.Order) DemoReceipt {
	return DemoReceipt{"subkite-demo", rand.Text(), o.ID, "paid", strconv.FormatInt(o.AmountMinor+1, 10), o.Currency}
}

func sendReceipt(t *testing.T, s *Service, receipt DemoReceipt) (store.Order, error) {
	t.Helper()
	raw, err := json.Marshal(receipt)
	require.NoError(t, err)
	return s.Receive(t.Context(), mockChannel(s.key), raw, signedHeader(hex.EncodeToString(sign(s.key, raw))))
}

func checkReview(t *testing.T, pool *db.DB, receipt DemoReceipt, code, state string, revision int) int64 {
	t.Helper()
	var id int64
	var gotCode, gotState string
	var gotRevision int
	require.NoError(t, pool.QueryRowContext(t.Context(), `SELECT id,code,state,revision FROM payment_reviews
		WHERE transaction_id=$1 AND order_id=$2`, receipt.Transaction, receipt.Order).Scan(&id, &gotCode, &gotState, &gotRevision))
	require.Equal(t, code, gotCode)
	require.Equal(t, state, gotState)
	require.Equal(t, revision, gotRevision)
	return id
}

func checkReviewOrder(t *testing.T, pool *db.DB, id, status string, pending, returned int32) store.Order {
	t.Helper()
	o, err := store.New(pool).FindOrder(t.Context(), id)
	require.NoError(t, err)
	require.Equal(t, status, OrderStatus(o, time.Now()))
	require.Equal(t, pending, o.ReviewPending)
	require.Equal(t, returned, o.ReviewReturned)
	return o
}

func TestReviewClassificationAndReplay(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, owner, _ := setup(t, pool)
		for _, code := range []string{"amount", "currency", "cancelled", "expired"} {
			o, err := s.Create(ctx, Purchase{Owner: owner, Kind: "purchase", Plan: "duo", Request: rand.Text()})
			require.NoError(t, err)
			if code == "cancelled" {
				_, err = s.Cancel(ctx, o.ID, owner)
				require.NoError(t, err)
			}
			if code == "cancelled" || code == "expired" {
				execFixture(t, pool, "UPDATE orders SET pay_before=$1 WHERE id=$2", time.Now().UTC().Add(-time.Hour), o.ID)
			}
			receipt := reviewReceipt(o)
			if code != "amount" {
				receipt.Currency = "USD"
			}
			for range 2 {
				got, err := sendReceipt(t, s, receipt)
				require.NoError(t, err)
				require.Equal(t, "review", got.Status)
				require.Equal(t, int32(1), got.ReviewPending)
				require.True(t, got.PaidAt.Valid)
				checkReview(t, pool, receipt, code, "open", 1)
			}
			receipt.Amount = "1"
			_, err = sendReceipt(t, s, receipt)
			require.ErrorIs(t, err, ErrConflict)
			receipt.Transaction = rand.Text()
			_, err = sendReceipt(t, s, receipt)
			require.NoError(t, err)
			checkReview(t, pool, receipt, "duplicate", "open", 1)
			checkReviewOrder(t, pool, o.ID, "review", 2, 0)
		}
		count(t, s, "payment_reviews", 8)
		count(t, s, "payment_events", 8)
		count(t, s, "notifications", 4)
		count(t, s, "entitlements", 0)
		count(t, s, "river_job", 0)
	})
}

func TestReviewUnavailableTarget(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, admin, o := reviewFixture(t, pool)
		paid, err := s.payForTest(ctx, o.ID, o.OwnerID)
		require.NoError(t, err)
		require.NoError(t, s.deliver(ctx, Deliver{Order: o.ID, Version: 1}))
		subID := paid.SubscriptionID.String
		renew, err := s.Create(ctx, Purchase{Owner: o.OwnerID, Kind: "renew", Plan: o.PlanID, Target: subID, Request: rand.Text()})
		require.NoError(t, err)
		paused, err := s.Pause(ctx, admin, subID, "测试停用", true)
		require.NoError(t, err)
		got, err := s.payForTest(ctx, renew.ID, o.OwnerID)
		require.NoError(t, err)
		require.Equal(t, "review", got.Status)
		id := checkReview(t, pool, DemoReceipt{Transaction: "demo-" + renew.ID, Order: renew.ID}, "target", "open", 1)
		require.NoError(t, s.ReviewPayment(ctx, admin, id, 1, "start", "核实目标"))
		require.NoError(t, s.ReviewPayment(ctx, admin, id, 2, "record_return", "目标已停用"))
		checkReviewOrder(t, pool, renew.ID, "returned", 0, 1)
		current, err := store.New(pool).FindSubscription(ctx, subID)
		require.NoError(t, err)
		require.Equal(t, paused, current)
		count(t, s, "entitlements", 1)
		count(t, s, "river_job", 1)
	})
}

func TestReviewAccessAndTransitions(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, admin, o := reviewFixture(t, pool)
		first, extra := reviewReceipt(o), reviewReceipt(o)
		for _, r := range []DemoReceipt{first, extra} {
			_, err := sendReceipt(t, s, r)
			require.NoError(t, err)
		}
		id := checkReview(t, pool, first, "amount", "open", 1)
		id2 := checkReview(t, pool, extra, "duplicate", "open", 1)
		for _, bad := range []struct {
			id             int64
			revision       int
			action, reason string
		}{
			{0, 1, "start", "开始核实"}, {id, 0, "start", "开始核实"}, {id, 1, "refund", "未知动作"}, {id, 1, "return", "旧模拟动作"},
			{id, 1, "start", "  "}, {id, 1, "start", "单"}, {id, 1, "start", strings.Repeat("字", 301)}, {id, 1, "start", "x\x00y"},
		} {
			require.ErrorIs(t, s.ReviewPayment(ctx, admin, bad.id, bad.revision, bad.action, bad.reason), ErrInvalid)
		}
		require.ErrorIs(t, s.ReviewPayment(ctx, admin, id2+1, 1, "start", "开始核实"), sql.ErrNoRows)
		require.ErrorIs(t, s.ReviewPayment(ctx, o.OwnerID, id, 1, "start", "开始核实"), sql.ErrNoRows)
		execFixture(t, pool, "UPDATE users SET support_enabled=true WHERE id=$1", o.OwnerID)
		require.ErrorIs(t, s.ReviewPayment(ctx, o.OwnerID, id, 1, "start", "开始核实"), sql.ErrNoRows)
		execFixture(t, pool, "UPDATE users SET disabled_at=CURRENT_TIMESTAMP WHERE id=$1", admin)
		require.ErrorIs(t, s.ReviewPayment(ctx, admin, id, 1, "start", "开始核实"), sql.ErrNoRows)
		execFixture(t, pool, "UPDATE users SET disabled_at=NULL WHERE id=$1", admin)
		require.ErrorIs(t, s.ReviewPayment(ctx, admin, id, 1, "record_return", "跳过核实"), ErrConflict)
		require.NoError(t, s.ReviewPayment(ctx, admin, id, 1, "start", "开始核实"))
		require.ErrorIs(t, s.ReviewPayment(ctx, admin, id, 2, "start", "重复核实"), ErrConflict)
		require.ErrorIs(t, s.ReviewPayment(ctx, admin, id, 1, "record_return", "旧版操作"), ErrConflict)
		checkReview(t, pool, first, "amount", "checking", 2)
		checkReviewOrder(t, pool, o.ID, "review", 2, 0)
		require.NoError(t, s.ReviewPayment(ctx, admin, id, 2, "record_return", "确认退回"))
		require.ErrorIs(t, s.ReviewPayment(ctx, admin, id, 3, "record_return", "重复退回"), ErrConflict)
		checkReview(t, pool, first, "amount", "returned", 3)
		checkReviewOrder(t, pool, o.ID, "review", 1, 1)
		require.NoError(t, s.ReviewPayment(ctx, admin, id2, 1, "start", "开始核实"))
		require.NoError(t, s.ReviewPayment(ctx, admin, id2, 2, "record_return", "确认退回"))
		checkReviewOrder(t, pool, o.ID, "returned", 0, 2)
		replay, err := sendReceipt(t, s, first)
		require.NoError(t, err)
		require.Equal(t, "returned", OrderStatus(replay, time.Now()))
		count(t, s, "payment_events", 2)
		count(t, s, "payment_reviews", 2)
		count(t, s, "subscriptions", 0)
		checkNotifications(t, pool, o, "payment.review", "payment.returned", "payment.returned")
		for _, review := range []int64{id, id2} {
			for action, why := range map[string]string{"payment.checking": "开始核实", "payment.returned": "确认退回"} {
				var n int
				require.NoError(t, pool.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_log
					WHERE actor_id=$1 AND subject=$2 AND action=$3 AND detail=$4`, admin, o.ID, action,
					fmt.Sprintf("review=%d %s", review, why)).Scan(&n))
				require.Equal(t, 1, n)
			}
		}
	})
}

func TestReviewExtraReceiptPreservesEntitlement(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, admin, o := reviewFixture(t, pool)
		paid, err := s.payForTest(ctx, o.ID, o.OwnerID)
		require.NoError(t, err)
		extra := reviewReceipt(o)
		extra.Amount = strconv.FormatInt(o.AmountMinor, 10)
		_, err = sendReceipt(t, s, extra)
		require.NoError(t, err)
		id := checkReview(t, pool, extra, "duplicate", "open", 1)
		checkReviewOrder(t, pool, o.ID, "processing", 1, 0)
		require.NoError(t, s.deliver(ctx, Deliver{Order: o.ID, Version: 1}))
		q := store.New(pool)
		before, err := q.FindSubscription(ctx, paid.SubscriptionID.String)
		require.NoError(t, err)
		afterDelivery := reviewReceipt(o)
		afterDelivery.Currency = "USD"
		_, err = sendReceipt(t, s, afterDelivery)
		require.NoError(t, err)
		id2 := checkReview(t, pool, afterDelivery, "duplicate", "open", 1)
		checkReviewOrder(t, pool, o.ID, "delivered", 2, 0)
		for _, key := range []int64{id, id2} {
			require.NoError(t, s.ReviewPayment(ctx, admin, key, 1, "start", "核对额外回执"))
			require.NoError(t, s.ReviewPayment(ctx, admin, key, 2, "record_return", "退回多收款项"))
		}
		complete := checkReviewOrder(t, pool, o.ID, "delivered", 0, 2)
		require.Equal(t, paid.PaidAt, complete.PaidAt)
		require.Equal(t, paid.SubscriptionID, complete.SubscriptionID)
		after, err := q.FindSubscription(ctx, paid.SubscriptionID.String)
		require.NoError(t, err)
		require.Equal(t, before, after)
		var amount int64
		require.NoError(t, pool.QueryRowContext(ctx, `SELECT amount_minor FROM payment_events
			WHERE order_id=$1 AND result='applied'`, o.ID).Scan(&amount))
		require.Equal(t, o.AmountMinor, amount)
		count(t, s, "payment_events", 3)
		count(t, s, "entitlements", 1)
		count(t, s, "delivery_tasks", 1)
		count(t, s, "river_job", 1)
		checkNotifications(t, pool, o, "payment.applied", "delivery.delivered", "payment.review", "payment.returned", "payment.returned")
	})
}

func TestReviewAtomicityAndConcurrency(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, admin, o := reviewFixture(t, pool)
		receipt := reviewReceipt(o)
		failAudit := func(action string) func() {
			fail := fmt.Sprintf("ALTER TABLE audit_log ADD CONSTRAINT fail_review CHECK(action <> '%s')", action)
			restore := "ALTER TABLE audit_log DROP CONSTRAINT fail_review"
			if pool.SQLite() {
				fail = fmt.Sprintf(`CREATE TRIGGER fail_review BEFORE INSERT ON audit_log WHEN NEW.action='%s'
					BEGIN SELECT RAISE(ABORT,'test failure'); END`, action)
				restore = "DROP TRIGGER fail_review"
			}
			execFixture(t, pool, fail)
			return func() { execFixture(t, pool, restore) }
		}
		restore := failAudit("payment.review")
		_, err := sendReceipt(t, s, receipt)
		require.Error(t, err)
		restore()
		checkReviewOrder(t, pool, o.ID, "pending", 0, 0)
		count(t, s, "payment_events", 0)
		count(t, s, "payment_reviews", 0)
		count(t, s, "notifications", 0)

		raw, err := json.Marshal(receipt)
		require.NoError(t, err)
		sig := hex.EncodeToString(sign(s.key, raw))
		race := func(run func() error, successes int) {
			var wg sync.WaitGroup
			var errs [8]error
			for i := range errs {
				wg.Go(func() { errs[i] = run() })
			}
			wg.Wait()
			var accepted int
			for _, e := range errs {
				if e == nil {
					accepted++
				} else {
					require.ErrorIs(t, e, ErrConflict)
				}
			}
			require.Equal(t, successes, accepted)
		}
		race(func() error {
			_, err := s.Receive(ctx, mockChannel(s.key), raw, signedHeader(sig))
			return err
		}, 8)
		id := checkReview(t, pool, receipt, "amount", "open", 1)
		count(t, s, "payment_events", 1)
		count(t, s, "payment_reviews", 1)
		race(func() error { return s.ReviewPayment(ctx, admin, id, 1, "start", "核实金额") }, 1)
		restore = failAudit("payment.returned")
		require.Error(t, s.ReviewPayment(ctx, admin, id, 2, "record_return", "确认退回"))
		restore()
		checkReview(t, pool, receipt, "amount", "checking", 2)
		checkReviewOrder(t, pool, o.ID, "review", 1, 0)
		checkNotifications(t, pool, o, "payment.review")
		race(func() error { return s.ReviewPayment(ctx, admin, id, 2, "record_return", "确认退回") }, 1)
		checkReview(t, pool, receipt, "amount", "returned", 3)
		checkReviewOrder(t, pool, o.ID, "returned", 0, 1)
		checkNotifications(t, pool, o, "payment.review", "payment.returned")
		count(t, s, "audit_log", 4) // order.created, payment.review, payment.checking and payment.returned

		// A later transaction reopens the order. Returning it while another
		// receipt arrives must retain the new case and both previous returns.
		extra := reviewReceipt(o)
		_, err = sendReceipt(t, s, extra)
		require.NoError(t, err)
		checkReviewOrder(t, pool, o.ID, "review", 1, 1)
		extraID := checkReview(t, pool, extra, "duplicate", "open", 1)
		require.NoError(t, s.ReviewPayment(ctx, admin, extraID, 1, "start", "核对额外回执"))
		var wg sync.WaitGroup
		var returnErr error
		wg.Go(func() { returnErr = s.ReviewPayment(ctx, admin, extraID, 2, "record_return", "退回额外款项") })
		latest := reviewReceipt(o)
		_, err = sendReceipt(t, s, latest)
		wg.Wait()
		require.NoError(t, err)
		require.NoError(t, returnErr)
		checkReview(t, pool, latest, "duplicate", "open", 1)
		checkReviewOrder(t, pool, o.ID, "review", 1, 2)
		checkNotifications(t, pool, o, "payment.review", "payment.returned", "payment.returned")
	})
}
