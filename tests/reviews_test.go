// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"context"
	"crypto/rand"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/testdb"
)

const reviewsPath = "/api/admin/payment-reviews"

// This adapter exists only in the test binary. A test can feed the service
// a verified event without exposing any payment or receipt route.
type stubChannel struct {
	receipt commerce.Receipt
}

func (c stubChannel) Verify(context.Context, []byte, http.Header) (commerce.Receipt, error) {
	return c.receipt, nil
}

func testReceipt(t *testing.T, order contract.Order) commerce.Receipt {
	t.Helper()
	amount, err := strconv.ParseInt(order.AmountMinor, 10, 64)
	require.NoError(t, err)
	return commerce.Receipt{
		Transaction: "synthetic-" + rand.Text(), Order: order.ID,
		Amount: amount, Currency: order.Currency,
	}
}

func (f shopFixture) send(t *testing.T, event commerce.Receipt) {
	t.Helper()
	order, err := f.orders.Receive(t.Context(), stubChannel{event}, nil, nil)
	require.NoError(t, err)
	require.Equal(t, event.Order, order.ID)
}

func reviewAction(action string, revision int, reason string) map[string]any {
	return map[string]any{"action": action, "revision": revision, "reason": reason}
}

func TestPaymentReviewsAccessAndValidation(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		order := f.purchase(t)
		event := testReceipt(t, order)
		event.Currency = "USD"
		f.send(t, event)
		page := fetch[contract.PaymentReviewPage](t, f.admin, "GET", reviewsPath, nil)
		require.Len(t, page.Items, 1)
		item := page.Items[0]
		require.Equal(t, "currency", item.Code)
		require.Equal(t, order.Currency, item.ExpectedCurrency)
		require.Equal(t, event.Currency, item.ReceivedCurrency)
		path := reviewsPath + "/" + item.ID
		start := reviewAction("start", 1, "核对币种")
		applicant := newBrowser(t, f.owner.origin)
		creds := register(t, applicant)
		id := fetch[contract.User](t, applicant, "GET", "/api/me", nil).ID
		f.admin.request(t, "POST", "/api/admin/users/"+id+"/support", supportChange(true, 1, "客服排班"), 200)
		support := supportLogin(t, f.admin.origin, creds, id, "support")
		for _, tc := range []struct {
			b      *browser
			status int
		}{{newBrowser(t, f.admin.origin), 401}, {f.owner, 404}, {support, 403}} {
			tc.b.request(t, "GET", reviewsPath, nil, tc.status)
			tc.b.request(t, "POST", path, start, tc.status)
		}
		support.request(t, "GET", "/api/orders/"+order.ID, nil, 404)
		for _, query := range []string{
			"?before=0", "?before=-1", "?before=9223372036854775808", "?state=unknown",
			"?orderId=" + strings.Repeat("a", 129),
		} {
			f.admin.request(t, "GET", reviewsPath+query, nil, 400)
		}
		for _, invalid := range []string{"0", "-1", "invalid", "9223372036854775808"} {
			f.admin.request(t, "POST", reviewsPath+"/"+invalid, start, 400)
		}
		f.admin.request(t, "POST", reviewsPath+"/9223372036854775807", start, 404)
		for _, key := range []string{"action", "revision", "reason"} {
			input := reviewAction("start", 1, "缺失字段")
			delete(input, key)
			f.admin.request(t, "POST", path, input, 400)
		}
		for _, input := range []map[string]any{
			reviewAction("return", 1, "已移除的旧操作"), reviewAction("approve", 1, "无效操作"), reviewAction("start", 0, "无效版本"),
			reviewAction("start", 1, " "), reviewAction("start", 1, strings.Repeat("字", 301)),
		} {
			f.admin.request(t, "POST", path, input, 400)
		}
		conflict := f.admin.request(t, "POST", path, reviewAction("start", 2, "版本错误"), 409)
		require.Equal(t, "review_conflict", ticketResponse[contract.Error](t, conflict).Code)
		f.admin.request(t, "POST", path, reviewAction("record_return", 1, "不能跳过核对"), 409)
		require.Equal(t, page, fetch[contract.PaymentReviewPage](t, f.admin, "GET", reviewsPath, nil))
		checkUnread(t, f.owner, 1)

		// Unrecognized currency text from the adapter must not be
		// reflected verbatim in the administrator's queue.
		malformed := testReceipt(t, f.purchase(t))
		malformed.Currency = "private-" + rand.Text()
		f.send(t, malformed)
		list := f.admin.request(t, "GET", reviewsPath+"?orderId="+malformed.Order, nil, 200)
		filtered := ticketResponse[contract.PaymentReviewPage](t, list, malformed.Transaction, malformed.Currency)
		require.Len(t, filtered.Items, 1)
		require.Equal(t, "OTHER", filtered.Items[0].ReceivedCurrency)
	})
}

func TestPaymentReviewsReturnAndPrivacy(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		order := f.purchase(t)
		event := testReceipt(t, order)
		event.Amount = 1
		f.send(t, event)
		f.send(t, event)
		startReason, returnReason := "verify-"+rand.Text(), "return-"+rand.Text()
		private := []string{
			event.Transaction, sessionToken(t, f.admin), sessionToken(t, f.owner),
			f.creds.Password, f.creds.Email, startReason, returnReason,
		}
		page := func() contract.PaymentReviewPage {
			t.Helper()
			return ticketResponse[contract.PaymentReviewPage](t, f.admin.request(t, "GET", reviewsPath, nil, 200), private...)
		}
		initial := page()
		require.Len(t, initial.Items, 1)
		require.Equal(t, 1, initial.PendingCount)
		open := initial.Items[0]
		require.Regexp(t, "^[1-9][0-9]*$", open.ID)
		require.Equal(t, order.ID, open.OrderID)
		require.Equal(t, order.PlanName, open.PlanName)
		require.Equal(t, "amount", open.Code)
		require.Equal(t, "open", open.State)
		require.Equal(t, 1, open.Revision)
		require.Equal(t, order.AmountMinor, open.ExpectedMinor)
		require.Equal(t, strconv.FormatInt(event.Amount, 10), open.ReceivedMinor)
		_, err := time.Parse(time.RFC3339Nano, open.CreatedAt)
		require.NoError(t, err)

		owner := fetch[contract.User](t, f.owner, "GET", "/api/me", nil)
		checkOrder := func(status string, pending, returned int) {
			t.Helper()
			visible := ticketResponse[contract.Order](t, f.owner.request(t, "GET", "/api/orders/"+order.ID, nil, 200), private...)
			require.Equal(t, status, visible.Status)
			require.Equal(t, pending, visible.ReviewPending)
			require.Equal(t, returned, visible.ReviewReturned)
			require.Empty(t, visible.SubscriptionID)
			require.Nil(t, visible.OwnerID)
			list := f.owner.request(t, "GET", "/api/orders", nil, 200)
			require.Equal(t, []contract.Order{visible}, ticketResponse[[]contract.Order](t, list, private...))
			visible.OwnerID = &owner.ID
			staff := f.admin.request(t, "GET", "/api/admin/orders", nil, 200)
			require.Equal(t, []contract.Order{visible}, ticketResponse[[]contract.Order](t, staff, private...))
			require.Empty(t, fetch[[]contract.Subscription](t, f.owner, "GET", "/api/subscriptions", nil))
			overview := fetch[contract.AdminOverview](t, f.admin, "GET", "/api/admin/overview", nil)
			require.Equal(t, pending, overview.AttentionOrders)
			require.Zero(t, overview.PaidOrders)
			require.Equal(t, "0", overview.RevenueMinor)
		}
		checkOrder("review", 1, 0)
		path := reviewsPath + "/" + open.ID
		change := func(action string, revision int, reason string) contract.PaymentReview {
			t.Helper()
			raw := f.admin.request(t, "POST", path, reviewAction(action, revision, reason), 200)
			result := ticketResponse[contract.PaymentReview](t, raw, private...)
			require.Equal(t, open.ID, result.ID)
			require.Equal(t, open.CreatedAt, result.CreatedAt)
			require.Equal(t, revision+1, result.Revision)
			_, err := time.Parse(time.RFC3339Nano, result.UpdatedAt)
			require.NoError(t, err)
			return result
		}
		checking := change("start", 1, startReason)
		require.Equal(t, "checking", checking.State)
		require.Equal(t, contract.PaymentReviewPage{Items: []contract.PaymentReview{checking}, PendingCount: 1}, page())
		f.admin.request(t, "POST", path, reviewAction("start", 2, startReason), 409)
		f.admin.request(t, "POST", path, reviewAction("record_return", 1, returnReason), 409)
		checkOrder("review", 1, 0)
		checkUnread(t, f.owner, 1)
		returned := change("record_return", 2, returnReason)
		require.Equal(t, "returned", returned.State)
		f.admin.request(t, "POST", path, reviewAction("record_return", 3, returnReason), 409)
		f.admin.request(t, "POST", path, reviewAction("start", 3, startReason), 409)
		f.send(t, event)
		require.Equal(t, contract.PaymentReviewPage{Items: []contract.PaymentReview{returned}}, page())
		checkOrder("returned", 0, 1)
		feed := ticketResponse[contract.NotificationPage](t, f.owner.request(t, "GET", notificationsPath, nil, 200), private...)
		require.Len(t, feed.Items, 2)
		for i, kind := range []string{"payment.returned", "payment.review"} {
			require.Equal(t, kind, feed.Items[i].Kind)
			require.Equal(t, order.ID, feed.Items[i].ResourceID)
			require.Equal(t, order.PlanName, feed.Items[i].Label)
		}
		checkUnread(t, f.owner, 2)
		checkAdminInboxEmpty(t, pool, f.admin)
		audit := ticketResponse[[]contract.AuditEntry](t, f.admin.request(t, "GET", "/api/admin/audit", nil, 200),
			event.Transaction, sessionToken(t, f.admin), f.creds.Password)
		var actions []string
		for _, entry := range audit {
			if entry.Action == "payment.checking" || entry.Action == "payment.returned" {
				require.True(t, entry.Actor == "operator@example.test" && entry.Subject == order.ID)
				actions = append(actions, entry.Action)
				if entry.Action == "payment.checking" {
					require.True(t, strings.Contains(entry.Detail, startReason))
				} else {
					require.True(t, strings.Contains(entry.Detail, returnReason))
				}
			}
		}
		require.ElementsMatch(t, []string{"payment.checking", "payment.returned"}, actions)
		// A support ticket can show the outcome without exposing any
		// transaction identifiers or internal review notes.
		in := ticketInput()
		in["resourceType"], in["resourceId"] = "order", order.ID
		ticket := fetch[contract.TicketDetail](t, f.owner, "POST", ticketsPath, in)
		raw := f.admin.request(t, "GET", adminTicketsPath+"/"+ticket.Ticket.ID+"/context", nil, 200)
		context := ticketResponse[contract.TicketContext](t, raw, private...)
		require.Equal(t, "returned", context.Status)
		require.Equal(t, order.ID, context.ResourceID)
	})
}

func TestPaymentReviewsDuplicatePreservesDelivery(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		pending := f.purchase(t)
		first := testReceipt(t, pending)
		f.send(t, first)
		delivered := awaitDelivery(t, f.owner, pending)
		f.admin.request(t, "POST", grantPath(delivered.ID), grantInput(grantReason, false), 409)
		download := issue(t, f.owner, delivered.SubscriptionID, f.creds.Password)
		original := onlySubscription(t, f.owner)
		one, two := testReceipt(t, delivered), testReceipt(t, delivered)
		f.send(t, one)
		f.send(t, two)
		f.send(t, one)
		hidden := []string{one.Transaction, two.Transaction, first.Transaction, strings.TrimPrefix(download, "/sub/")}
		check := func(pending, returned, attention int) {
			t.Helper()
			raw := f.owner.request(t, "GET", "/api/orders/"+delivered.ID, nil, 200)
			want := delivered
			want.ReviewPending, want.ReviewReturned = pending, returned
			require.Equal(t, want, ticketResponse[contract.Order](t, raw, hidden...))
			require.Equal(t, original, onlySubscription(t, f.owner))
			f.guest.request(t, "GET", download, nil, 200)
			overview := fetch[contract.AdminOverview](t, f.admin, "GET", "/api/admin/overview", nil)
			require.Equal(t, attention, overview.AttentionOrders)
			require.Equal(t, 1, overview.PaidOrders)
			require.Equal(t, 1, overview.ActiveSubscriptions)
			require.Equal(t, delivered.AmountMinor, overview.RevenueMinor)
		}
		// Two distinct extra receipts require two decisions but only one
		// order should enter the dashboard's attention count.
		check(2, 0, 1)
		raw := f.admin.request(t, "GET", reviewsPath+"?orderId="+delivered.ID, nil, 200)
		page := ticketResponse[contract.PaymentReviewPage](t, raw, hidden...)
		require.Len(t, page.Items, 2)
		require.Equal(t, 2, page.PendingCount)
		require.NotEqual(t, page.Items[0].ID, page.Items[1].ID)
		for i, item := range page.Items {
			require.Equal(t, "duplicate", item.Code)
			require.Equal(t, delivered.ID, item.OrderID)
			path := reviewsPath + "/" + item.ID
			f.admin.request(t, "POST", path, reviewAction("start", 1, "核对额外收款"), 200)
			f.admin.request(t, "POST", path, reviewAction("record_return", 2, "登记已退回额外收款"), 200)
			check(1-i, 1+i, 1-i)
		}
		// The review alert is deduplicated by order, while each recorded
		// return receives a separate confirmation.
		feed := ticketResponse[contract.NotificationPage](t, f.owner.request(t, "GET", notificationsPath, nil, 200), hidden...)
		kinds := map[string]int{}
		for _, notification := range feed.Items {
			kinds[notification.Kind]++
		}
		require.Equal(t, map[string]int{
			"payment.applied": 1, "delivery.delivered": 1, "subscription.link": 1,
			"payment.review": 1, "payment.returned": 2,
		}, kinds)
		checkUnread(t, f.owner, 6)
	})
}

func TestLegacyReceiptsAreLabeledAndExcludedFromRevenue(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		legacy := f.purchase(t)
		f.send(t, testReceipt(t, legacy))
		legacy = awaitDelivery(t, f.owner, legacy)
		f.send(t, testReceipt(t, legacy))
		// Recreate the provenance marker left by the simulator migration.
		_, err := pool.ExecContext(t.Context(), "UPDATE orders SET legacy_payment=true WHERE id=$1", legacy.ID)
		require.NoError(t, err)
		live := f.purchase(t)
		f.send(t, testReceipt(t, live))
		live = awaitDelivery(t, f.owner, live)
		require.Nil(t, live.LegacyPayment)

		legacy.LegacyPayment = new(true)
		legacy.ReviewPending = 1
		require.Equal(t, legacy, fetch[contract.Order](t, f.owner, "GET", "/api/orders/"+legacy.ID, nil))
		owner := fetch[contract.User](t, f.owner, "GET", "/api/me", nil)
		legacy.OwnerID, live.OwnerID = &owner.ID, &owner.ID
		require.ElementsMatch(t, []contract.Order{legacy, live}, fetch[[]contract.Order](t, f.admin, "GET", "/api/admin/orders", nil))
		page := fetch[contract.PaymentReviewPage](t, f.admin, "GET", reviewsPath, nil)
		require.Len(t, page.Items, 1)
		require.Equal(t, legacy.ID, page.Items[0].OrderID)
		require.Equal(t, new(true), page.Items[0].LegacyPayment)
		overview := fetch[contract.AdminOverview](t, f.admin, "GET", "/api/admin/overview", nil)
		require.Equal(t, 1, overview.PaidOrders)
		require.Equal(t, live.AmountMinor, overview.RevenueMinor)
		require.Equal(t, 2, overview.ActiveSubscriptions)
	})
}

func TestPaymentReviewsPaginationAndFilters(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		ids := make([]string, 21)
		for i := range ids {
			order := f.purchase(t)
			ids[i] = order.ID
			event := testReceipt(t, order)
			if i == 0 {
				f.owner.request(t, "POST", "/api/orders/"+order.ID+"/cancel", nil, 200)
			} else {
				event.Amount = 1
			}
			f.send(t, event)
		}
		list := func(query string, pending int) contract.PaymentReviewPage {
			t.Helper()
			page := fetch[contract.PaymentReviewPage](t, f.admin, "GET", reviewsPath+query, nil)
			require.Equal(t, pending, page.PendingCount)
			return page
		}
		first := list("?state=open", 21)
		require.Len(t, first.Items, 20)
		var previous int64
		for i, item := range first.Items {
			id, err := strconv.ParseInt(item.ID, 10, 64)
			require.NoError(t, err)
			require.Positive(t, id)
			if i > 0 {
				require.Less(t, id, previous)
			}
			previous = id
			require.Equal(t, ids[20-i], item.OrderID)
		}
		require.Equal(t, first.Items[19].ID, first.NextBefore)
		second := list("?state=open&before="+first.NextBefore, 21)
		require.Len(t, second.Items, 1)
		require.Empty(t, second.NextBefore)
		oldest := second.Items[0]
		require.Equal(t, ids[0], oldest.OrderID)
		require.Equal(t, "cancelled", oldest.Code)
		path := reviewsPath + "/" + oldest.ID
		checking := fetch[contract.PaymentReview](t, f.admin, "POST", path, reviewAction("start", 1, "核对取消后收款"))
		require.Equal(t, []contract.PaymentReview{checking}, list("?state=checking", 21).Items)
		require.Equal(t, []contract.PaymentReview{}, list("?state=open&orderId="+oldest.OrderID, 21).Items)
		remaining := list("?state=open", 21)
		require.Equal(t, first.Items, remaining.Items)
		require.Empty(t, remaining.NextBefore)
		returned := fetch[contract.PaymentReview](t, f.admin, "POST", path, reviewAction("record_return", 2, "登记已退回"))
		require.Equal(t, []contract.PaymentReview{returned}, list("?state=returned", 20).Items)
		require.Equal(t, []contract.PaymentReview{returned}, list("?orderId="+oldest.OrderID, 20).Items)
		require.Equal(t, []contract.PaymentReview{}, list("?before=1", 20).Items)
		require.Equal(t, 20, fetch[contract.AdminOverview](t, f.admin, "GET", "/api/admin/overview", nil).AttentionOrders)
	})
}
