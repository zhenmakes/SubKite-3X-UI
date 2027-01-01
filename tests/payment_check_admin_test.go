// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/testdb"
)

func TestPaymentCheckAdminVisibility(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		f.orders.SetPaymentOrigin(shopOrigin)
		key := enableAlipay(t, f, 1)
		order := f.purchase(t)
		adminOrders := func() *contract.PaymentCheck {
			t.Helper()
			orders := fetch[[]contract.Order](t, f.admin, "GET", "/api/admin/orders", nil)
			require.Len(t, orders, 1)
			return orders[0].PaymentCheck
		}
		overview := func() contract.AdminOverview {
			t.Helper()
			return fetch[contract.AdminOverview](t, f.admin, "GET", "/api/admin/overview", nil)
		}
		require.Nil(t, adminOrders())
		trade := checkout(t, f, order, "desktop")
		// These reads never expose the gateway order reference or a job lease.
		require.NotContains(t, string(f.admin.request(t, "GET", "/api/admin/orders", nil, 200)), trade.Number)
		pending := adminOrders()
		require.NotNil(t, pending)
		require.Equal(t, contract.CheckPending, pending.State)
		require.Zero(t, pending.Attempts)
		require.Nil(t, pending.LastAt)
		require.NotNil(t, pending.NextAt)
		for _, path := range []string{"/api/orders", "/api/orders/" + order.ID} {
			require.NotContains(t, string(f.owner.request(t, "GET", path, nil, 200)), "paymentCheck")
		}
		supportBrowser(t, f.admin, f.owner.origin).request(t, "GET", "/api/admin/orders", nil, 403)
		last := time.Now().UTC().Truncate(time.Second)
		next := last.Add(time.Minute)
		set := func(state string, scheduled int64) {
			t.Helper()
			_, err := pool.ExecContext(t.Context(), "UPDATE payment_checks SET state=$1,last_at=$2,next_at=$3,attempts=2 WHERE order_id=$4", state, last.Unix(), scheduled, order.ID)
			require.NoError(t, err)
		}
		expected := &contract.PaymentCheck{Attempts: 2, State: contract.CheckRunning, LastAt: new(last.Format(time.RFC3339))}
		set("checking", next.Unix())
		require.Equal(t, expected, adminOrders())
		expected.State, expected.NextAt = contract.CheckRetrying, new(next.Format(time.RFC3339))
		set("retrying", next.Unix())
		require.Equal(t, expected, adminOrders())
		require.Zero(t, overview().AttentionOrders)
		set("finished", 0)
		expected.State, expected.NextAt = contract.CheckFinished, nil
		require.Equal(t, expected, adminOrders())
		require.Zero(t, overview().AttentionOrders)
		set("attention", 0)
		expected.State = contract.CheckAttention
		require.Equal(t, expected, adminOrders())
		stats := overview()
		require.Equal(t, 1, stats.AttentionOrders)
		require.Zero(t, stats.PaidOrders)
		require.Equal(t, "0", stats.RevenueMinor)
		notifyAlipay(t, f.guest, "", trade.signed(t, key, "TRADE_SUCCESS"), 200)
		require.Nil(t, adminOrders())
		require.Zero(t, overview().AttentionOrders)
	})
}
