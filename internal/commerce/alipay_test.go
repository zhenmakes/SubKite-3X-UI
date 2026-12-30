// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"database/sql"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/zhenmakes/paykoi"
	"github.com/zhenmakes/paykoi/alipay"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/testdb"
)

type alipayQueryResult struct {
	payment paykoi.Payment
	err     error
}

func (q alipayQueryResult) Query(_ context.Context, _ string) (paykoi.Payment, error) {
	return q.payment, q.err
}

func TestAlipayQueryAndNotificationShareAccounting(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, _, o := reviewFixture(t, pool)
		a := alipayAttempt{order: o.ID, number: "test_order"}
		paid := paykoi.Payment{
			Status: paykoi.StatusPaid, OrderID: a.number, TradeID: "confirmed",
			Amount: paykoi.Amount{Minor: o.AmountMinor, Currency: o.Currency},
		}
		for _, tc := range []struct {
			result alipayQueryResult
			want   error
		}{
			{alipayQueryResult{payment: paid, err: context.DeadlineExceeded}, ErrPaymentQuery},
			{alipayQueryResult{err: paykoi.ErrInvalidSignature}, ErrPaymentQuery},
			{alipayQueryResult{err: &alipay.APIError{Code: "40004", SubCode: "ACQ.TRADE_NOT_EXIST"}}, ErrUnconfirmed},
			{alipayQueryResult{payment: paykoi.Payment{OrderID: a.number, TradeID: "pending", Status: paykoi.StatusPending}}, ErrUnconfirmed},
			{alipayQueryResult{payment: paykoi.Payment{OrderID: "unrelated", TradeID: "other", Status: paykoi.StatusPaid}}, ErrInvalid},
		} {
			_, err := s.queryAlipay(ctx, a, tc.result)
			require.ErrorIs(t, err, tc.want)
		}
		count(t, s, "payment_events", 0)
		count(t, s, "entitlements", 0)

		var wg sync.WaitGroup
		var queryErr, notifyErr error
		wg.Go(func() { _, queryErr = s.queryAlipay(ctx, a, alipayQueryResult{payment: paid}) })
		wg.Go(func() { _, notifyErr = s.settleAlipay(ctx, a, paid) })
		wg.Wait()
		require.NoError(t, queryErr)
		require.NoError(t, notifyErr)
		count(t, s, "payment_events", 1)
		count(t, s, "entitlements", 1)
		count(t, s, "delivery_tasks", 1)
		count(t, s, "payment_reviews", 0)
		var receipt string
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT transaction_id FROM payment_events WHERE order_id=$1", o.ID).Scan(&receipt))
		require.Equal(t, "alipay-sandbox:confirmed", receipt)
		_, err := s.CheckAlipay(ctx, o.ID, o.OwnerID)
		require.ErrorIs(t, err, sql.ErrNoRows) // no attempt was registered by the test double
	})
}
