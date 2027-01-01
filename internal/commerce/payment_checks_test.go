// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/testdb"
)

func TestPaymentCheckSchedule(t *testing.T) {
	deadline := time.Now().UTC().Truncate(time.Second)
	for _, tt := range []struct {
		offset time.Duration
		retry  bool
		want   time.Duration
	}{
		{-10 * time.Minute, false, -5 * time.Minute},
		{-10 * time.Minute, true, -9 * time.Minute},
		{-time.Minute, false, -30 * time.Second},
		{-30 * time.Second, false, time.Minute},
		{0, true, time.Minute},
		{3 * time.Minute, true, 5 * time.Minute},
		{17 * time.Minute, false, 30 * time.Minute},
		{90 * time.Minute, false, 2 * time.Hour},
		{5 * time.Hour, false, 6 * time.Hour},
		{6 * time.Hour, false, 12 * time.Hour},
		{16 * time.Hour, true, 24*time.Hour - 5*time.Minute},
	} {
		require.Equal(t, deadline.Add(tt.want).Unix(), nextPaymentCheck(deadline.Add(tt.offset), deadline, tt.retry))
	}
	for _, offset := range []time.Duration{24*time.Hour - 5*time.Minute, 24 * time.Hour, 48 * time.Hour} {
		require.Zero(t, nextPaymentCheck(deadline.Add(offset), deadline, true))
	}
}

func TestPaymentCheckLeaseAndRestart(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, o, _ := checkoutFixture(t, pool)
		start := time.Now().UTC().Truncate(time.Second)
		_, err := s.Checkout(ctx, o.ID, o.OwnerID)
		require.NoError(t, err)
		_, err = s.duePaymentCheck(ctx, start)
		require.ErrorIs(t, err, sql.ErrNoRows)
		now := start.Add(2 * time.Minute)
		original, err := s.duePaymentCheck(ctx, now)
		require.NoError(t, err)
		require.GreaterOrEqual(t, original.next, start.Add(time.Minute).Unix())
		require.Equal(t, "pending", original.state)
		// Competing workers read the same candidate but only one can claim it.
		var wg sync.WaitGroup
		var errs [8]error
		var won [8]bool
		for i := range won {
			wg.Go(func() { won[i], errs[i] = s.claimPaymentCheck(ctx, original, now) })
		}
		wg.Wait()
		winners := 0
		for i := range won {
			require.NoError(t, errs[i])
			if won[i] {
				winners++
			}
		}
		require.Equal(t, 1, winners)
		// A buyer reopening checkout must not reset the in-flight lease.
		_, err = s.Checkout(ctx, o.ID, o.OwnerID)
		require.NoError(t, err)
		restarted, err := New(pool, s.panel, s.key, false)
		require.NoError(t, err)
		_, err = restarted.duePaymentCheck(ctx, now.Add(paymentCheckLease-time.Second))
		require.ErrorIs(t, err, sql.ErrNoRows)
		now = now.Add(paymentCheckLease)
		recovered, err := restarted.duePaymentCheck(ctx, now)
		require.NoError(t, err)
		require.Equal(t, 1, recovered.attempts)
		require.Equal(t, "checking", recovered.state)
		ok, err := restarted.claimPaymentCheck(ctx, recovered, now)
		require.NoError(t, err)
		require.True(t, ok)
		require.NoError(t, s.finishPaymentCheck(ctx, original, now, ErrUnconfirmed))
		_, err = restarted.duePaymentCheck(ctx, now.Add(paymentCheckLease))
		require.NoError(t, err, "stale response must not overwrite a new lease")
		require.NoError(t, restarted.finishPaymentCheck(ctx, recovered, now, ErrPaymentQuery))
		retry, err := s.duePaymentCheck(ctx, now.Add(time.Minute))
		require.NoError(t, err)
		require.Equal(t, "retrying", retry.state)
		require.Equal(t, 2, retry.attempts)
		require.Equal(t, now.Unix(), retry.last)
	})
}

func TestPaymentCheckManualCooldownAndFinalState(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, o, gateway := checkoutFixture(t, pool)
		_, err := s.Checkout(ctx, o.ID, o.OwnerID)
		require.NoError(t, err)
		calls := 0
		gateway.handle = func(_ string, biz map[string]string) (*http.Response, error) {
			calls++
			return alipayProbeReply(gateway, biz["out_trade_no"], "19.00", "WAIT_BUYER_PAY", true), nil
		}
		_, err = s.CheckPayment(ctx, o.ID, o.OwnerID)
		require.ErrorIs(t, err, ErrUnconfirmed)
		execFixture(t, pool, "UPDATE payment_checks SET next_at=1 WHERE order_id=$1", o.ID)
		ok, err := s.checkOnePayment(ctx)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, 1, calls)
		deferred, err := s.duePaymentCheck(ctx, time.Now().Add(10*time.Second))
		require.NoError(t, err)
		require.Equal(t, "pending", deferred.state)
		require.Zero(t, deferred.attempts)
		require.Zero(t, deferred.last)

		for _, state := range []string{"finished", "attention"} {
			execFixture(t, pool, "UPDATE orders SET pay_before=$1 WHERE id=$2", time.Now().UTC().Add(-paymentCheckWindow+2*time.Minute), o.ID)
			execFixture(t, pool, "UPDATE alipay_attempts SET last_query_at=0 WHERE order_id=$1", o.ID)
			execFixture(t, pool, "UPDATE payment_checks SET state='unconfirmed',next_at=1 WHERE order_id=$1", o.ID)
			if state == "attention" {
				gateway.handle = func(string, map[string]string) (*http.Response, error) {
					return nil, errors.New("transport unavailable")
				}
			}
			ok, err = s.checkOnePayment(ctx)
			require.NoError(t, err)
			require.True(t, ok)
			var got string
			var next int64
			require.NoError(t, pool.QueryRowContext(ctx, "SELECT state,next_at FROM payment_checks WHERE order_id=$1", o.ID).Scan(&got, &next))
			require.Equal(t, state, got)
			require.Zero(t, next)
			ok, err = s.checkOnePayment(ctx)
			require.NoError(t, err)
			require.False(t, ok)
		}
		count(t, s, "payment_events", 0)
		count(t, s, "entitlements", 0)
	})
}

func TestPaymentCheckMissedWindowBatch(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, owner, _ := setup(t, pool)
		ctx := t.Context()
		for range 3 {
			o, err := s.Create(ctx, Purchase{Owner: owner, Kind: "purchase", Plan: "duo", Request: rand.Text()})
			require.NoError(t, err)
			execFixture(t, pool, "INSERT INTO alipay_attempts(order_id,out_trade_no,revision) VALUES ($1,$2,1)", o.ID, rand.Text())
			execFixture(t, pool, "INSERT INTO payment_checks(order_id,next_at) VALUES ($1,1)", o.ID)
		}
		execFixture(t, pool, "UPDATE orders SET pay_before=$1", time.Now().UTC().Add(-25*time.Hour))
		ok, err := s.checkOnePayment(ctx)
		require.NoError(t, err)
		require.True(t, ok)
		var retired int
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM payment_checks WHERE state='attention' AND next_at=0 AND attempts=0 AND last_at=0").Scan(&retired))
		require.Equal(t, 3, retired)
		ok, err = s.checkOnePayment(ctx)
		require.NoError(t, err)
		require.False(t, ok)
		count(t, s, "payment_events", 0)
		count(t, s, "delivery_tasks", 0)
	})
}

func TestPaymentCheckWorkerLateReceipt(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		s, order, gateway := checkoutFixture(t, pool)
		_, err := s.Checkout(ctx, order.ID, order.OwnerID)
		require.NoError(t, err)
		execFixture(t, pool, "UPDATE orders SET pay_before=$1 WHERE id=$2", time.Now().UTC().Add(-time.Hour), order.ID)
		execFixture(t, pool, "UPDATE payment_checks SET next_at=1 WHERE order_id=$1", order.ID)
		calls := 0
		gateway.handle = func(method string, biz map[string]string) (*http.Response, error) {
			calls++
			require.Equal(t, "alipay.trade.query", method)
			amount := fmt.Sprintf("%d.%02d", order.AmountMinor/100, order.AmountMinor%100)
			return alipayProbeReply(gateway, biz["out_trade_no"], amount, "TRADE_SUCCESS", true), nil
		}
		// Exercise the worker entry point with no callback or browser. Shut
		// it down as soon as the atomic payment/review transaction commits.
		done := make(chan struct{})
		go func() {
			defer close(done)
			tick := time.NewTicker(20 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
					var state string
					if pool.QueryRowContext(ctx, "SELECT state FROM payment_checks WHERE order_id=$1", order.ID).Scan(&state) == nil && state == "settled" {
						cancel()
						return
					}
				}
			}
		}()
		s.RunPaymentChecks(ctx)
		<-done
		require.ErrorIs(t, ctx.Err(), context.Canceled)
		require.Equal(t, 1, calls)
		checkReviewOrder(t, pool, order.ID, "review", 1, 0)
		checkReview(t, pool, DemoReceipt{Order: order.ID, Transaction: "alipay-sandbox:T123"}, "expired", "open", 1)
		count(t, s, "payment_events", 1)
		count(t, s, "entitlements", 0)
		count(t, s, "delivery_tasks", 0)
	})
}
