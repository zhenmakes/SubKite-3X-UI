// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/testdb"
)

func TestGrantAccessAndValidation(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		pending := f.purchase(t)
		require.Nil(t, pending.OwnerID)
		owner := fetch[contract.User](t, f.owner, "GET", "/api/me", nil)
		require.Equal(t, []contract.Order{pending}, fetch[[]contract.Order](t, f.owner, "GET", "/api/orders", nil))
		staffView := pending
		staffView.OwnerID = &owner.ID
		require.Equal(t, []contract.Order{staffView}, fetch[[]contract.Order](t, f.admin, "GET", "/api/admin/orders", nil))
		path := grantPath(pending.ID)
		valid := grantInput(grantReason, false)
		newBrowser(t, f.admin.origin).request(t, "POST", path, valid, 401)
		f.owner.request(t, "POST", path, valid, 404)
		supportBrowser(t, f.admin, f.owner.origin).request(t, "POST", path, valid, 403)
		for _, input := range []any{
			contract.Reason{Reason: grantReason}, contract.GrantInput{Reason: grantReason},
			grantInput(" ", false), grantInput("短", false),
			map[string]any{"reason": grantReason, "xuiDelivery": false, "amountMinor": "1"},
			map[string]any{"reason": grantReason, "xuiDelivery": false, "ownerId": rand.Text()},
		} {
			f.admin.request(t, "POST", path, input, 400)
		}
		require.Equal(t, pending, fetch[contract.Order](t, f.owner, "GET", "/api/orders/"+pending.ID, nil))
		_, err := pool.ExecContext(t.Context(), "UPDATE orders SET pay_before=$1 WHERE id=$2",
			time.Now().UTC().Add(-time.Hour), pending.ID)
		require.NoError(t, err)
		f.admin.request(t, "POST", path, valid, 409)
		require.Empty(t, fetch[[]contract.Subscription](t, f.owner, "GET", "/api/subscriptions", nil))
		require.Empty(t, searchAudit(t, f.admin, map[string]string{"action": "order.granted"}).Items)
	})
}

func TestGrantAuditAndAccounting(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		pending := f.purchase(t)
		granted := grantAndWait(t, f.admin, f.owner, pending)
		require.Equal(t, pending.AmountMinor, granted.AmountMinor)
		require.Nil(t, granted.LegacyPayment)
		events, cursor := orderEvents(t, f, pending.ID, "", grantReason, "operator@example.test")
		require.Equal(t, []string{"delivery.delivered", "order.granted", "order.created"}, events)
		require.Empty(t, cursor)
		page := searchAudit(t, f.admin, map[string]string{"action": "order.granted"})
		require.Len(t, page.Items, 1)
		require.Equal(t, "operator@example.test", page.Items[0].Actor)
		require.Equal(t, pending.ID, page.Items[0].Subject)
		require.Equal(t, grantReason, page.Items[0].Detail)

		check := func(receipts int) {
			t.Helper()
			var count int
			require.NoError(t, pool.QueryRowContext(t.Context(), `SELECT
				(SELECT COUNT(*) FROM payment_events WHERE order_id=$1)
				FROM orders WHERE id=$1 AND paid_at IS NULL AND granted_at IS NOT NULL`, pending.ID).Scan(&count))
			require.Equal(t, receipts, count)
			overview := fetch[contract.AdminOverview](t, f.admin, "GET", "/api/admin/overview", nil)
			require.Zero(t, overview.PaidOrders)
			require.Equal(t, "0", overview.RevenueMinor)
			require.Equal(t, 1, overview.ActiveSubscriptions)
			require.Equal(t, granted.SubscriptionID, onlySubscription(t, f.owner).ID)
		}
		check(0)
		// A late receipt needs review, even when the original amount matches.
		event := testReceipt(t, pending)
		f.send(t, event)
		f.send(t, event)
		check(1)
		granted.ReviewPending = 1
		require.Equal(t, granted, fetch[contract.Order](t, f.owner, "GET", "/api/orders/"+pending.ID, nil))
		queue := fetch[contract.PaymentReviewPage](t, f.admin, "GET", reviewsPath, nil)
		require.Len(t, queue.Items, 1)
		require.Equal(t, "duplicate", queue.Items[0].Code)
	})
}
