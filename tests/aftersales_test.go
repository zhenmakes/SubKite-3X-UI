// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"crypto/rand"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/store"
	"subkite.local/subscriptions/internal/testdb"
)

func TestAfterSalesRefundAccessAndReview(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		f.orders.SetPaymentOrigin(shopOrigin)
		// Exercise the live confirmation guard with a local key pair and a
		// signed fixture. Never follow checkout links or approve a transfer.
		key := configureFixtureAlipay(t, f, 1, true)
		o := f.purchase(t)
		user, admin := "/api/orders/"+o.ID, "/api/admin/orders/"+o.ID
		before := fetch[contract.AfterSales](t, f.owner, "GET", user+"/after-sales", nil)
		require.Equal(t, contract.AfterSales{Compensations: []contract.CompensationInfo{}}, before)
		trade := liveAlipayCheckout(t, f, o)
		notifyAlipay(t, f.guest, "", trade.signed(t, key, "TRADE_SUCCESS"), 200)
		o = awaitDelivery(t, f.owner, o)
		apply := contract.RefundInput{Action: contract.RefundRequest, Reason: "尚未使用，申请退款"}
		f.guest.request(t, "GET", user+"/after-sales", nil, 401)
		f.guest.request(t, "POST", user+"/refund", apply, 401)
		register(t, f.guest)
		f.guest.request(t, "GET", user+"/after-sales", nil, 404)
		f.guest.request(t, "POST", user+"/refund", apply, 404)
		f.owner.request(t, "GET", admin+"/after-sales", nil, 404)
		f.owner.request(t, "POST", admin+"/refund", apply, 404)
		f.owner.request(t, "POST", user+"/compensate", nil, 404)
		staff := supportBrowser(t, f.admin, f.owner.origin)
		staff.request(t, "GET", admin+"/after-sales", nil, 403)
		staff.request(t, "POST", admin+"/refund", apply, 403)
		staff.request(t, "POST", admin+"/compensate", nil, 403)

		eligible := fetch[contract.AfterSales](t, f.owner, "GET", user+"/after-sales", nil)
		require.True(t, eligible.CanRequestRefund)
		require.False(t, eligible.CanCompensate)
		require.Nil(t, eligible.Refund)
		requested := fetch[contract.AfterSales](t, f.owner, "POST", user+"/refund", apply)
		require.NotNil(t, requested.Refund)
		require.Equal(t, contract.RefundRequested, requested.Refund.State)
		require.Equal(t, contract.RefundAccessFrozen, requested.Refund.Access)
		require.Equal(t, o.AmountMinor, requested.Refund.AmountMinor)
		require.Equal(t, o.Currency, requested.Refund.Currency)
		require.Positive(t, requested.Refund.Revision)
		require.Nil(t, requested.Refund.Reason)
		require.False(t, requested.CanRequestRefund)
		subs := fetch[[]contract.Subscription](t, f.owner, "GET", "/api/subscriptions", nil)
		require.Len(t, subs, 1)
		require.Equal(t, new(true), subs[0].RefundHold)
		f.owner.request(t, "POST", user+"/refund", apply, 409)
		review := fetch[contract.AfterSales](t, f.admin, "GET", admin+"/after-sales", nil)
		require.NotNil(t, review.Refund)
		require.Nil(t, review.Refund.ApprovalBlock)
		require.Equal(t, &apply.Reason, review.Refund.Reason)
		require.False(t, review.CanCompensate)
		for b, path := range map[*browser]string{f.admin: "/api/admin/orders", f.owner: "/api/orders"} {
			rows := fetch[[]contract.Order](t, b, "GET", path, nil)
			require.Len(t, rows, 1)
			require.Equal(t, new("requested"), rows[0].RefundState)
		}

		decision := contract.RefundInput{Revision: review.Refund.Revision, Reason: "需要进一步核实"}
		for _, action := range []contract.RefundInputAction{contract.RefundApprove, contract.RefundCheck, contract.RefundReject} {
			decision.Action = action
			f.owner.request(t, "POST", user+"/refund", decision, 403)
		}
		decision.Action = contract.RefundApprove
		f.admin.request(t, "POST", admin+"/refund", decision, 409)
		decision.Action = contract.RefundCheck
		f.admin.request(t, "POST", admin+"/refund", decision, 409)
		// A new usage reading during the hold can block approval. Its
		// diagnostic is visible only to the administrator reviewing it.
		_, err := pool.ExecContext(t.Context(), "UPDATE subscriptions SET used_bytes=1 WHERE id=$1", o.SubscriptionID)
		require.NoError(t, err)
		blocked := fetch[contract.AfterSales](t, f.admin, "GET", admin+"/after-sales", nil)
		require.NotNil(t, blocked.Refund)
		require.Equal(t, new(contract.ApprovalUsage), blocked.Refund.ApprovalBlock)
		require.NotContains(t, string(f.owner.request(t, "GET", user+"/after-sales", nil, 200)), "approvalBlock")
		decision.Action = contract.RefundReject
		rejected := fetch[contract.AfterSales](t, f.admin, "POST", admin+"/refund", decision)
		require.NotNil(t, rejected.Refund)
		require.Nil(t, rejected.Refund.ApprovalBlock)
		require.Equal(t, contract.RefundRejected, rejected.Refund.State)
		require.Equal(t, contract.RefundAccessUnchanged, rejected.Refund.Access)
		require.Greater(t, rejected.Refund.Revision, decision.Revision)
		subs = fetch[[]contract.Subscription](t, f.owner, "GET", "/api/subscriptions", nil)
		require.Len(t, subs, 1)
		require.Nil(t, subs[0].RefundHold)
		f.admin.request(t, "POST", admin+"/refund", decision, 409)
		raw := string(f.owner.request(t, "GET", user+"/after-sales", nil, 200))
		require.NotContains(t, raw, "reason")
		require.NotContains(t, raw, apply.Reason)
		require.NotContains(t, raw, decision.Reason)
		require.NotContains(t, raw, trade.Number)
		events, _ := orderEvents(t, f, o.ID, "", apply.Reason, decision.Reason, trade.Number)
		require.Contains(t, events, "refund.requested")
		require.Contains(t, events, "refund.rejected")
		checkLiveRevenue(t, f, o)
	})
}

func TestAfterSalesCompensation(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		o := grantAndWait(t, f.admin, f.owner, f.purchase(t))
		user, admin := "/api/orders/"+o.ID, "/api/admin/orders/"+o.ID
		view := fetch[contract.AfterSales](t, f.admin, "GET", admin+"/after-sales", nil)
		require.False(t, view.CanRequestRefund)
		require.True(t, view.CanCompensate)
		f.admin.request(t, "POST", admin+"/refund", contract.RefundInput{Action: contract.RefundRequest, Reason: "赠送不能退款"}, 409)

		subscription := func() store.Subscription {
			t.Helper()
			s, err := store.New(pool).FindSubscription(t.Context(), o.SubscriptionID)
			require.NoError(t, err)
			return s
		}
		before := subscription()
		compensate := func(in contract.CompensationInput, count int) {
			t.Helper()
			for range 2 {
				got := fetch[contract.AfterSales](t, f.admin, "POST", admin+"/compensate", in)
				require.Len(t, got.Compensations, count)
				c := got.Compensations[0]
				require.Equal(t, &in.Reason, c.Reason)
				require.Equal(t, in.Days, c.Days)
				require.Equal(t, in.QuotaBytes, c.QuotaBytes)
				require.NotEmpty(t, c.CreatedAt)
			}
			deadline := time.Now().Add(12 * time.Second)
			for {
				got := fetch[contract.AfterSales](t, f.admin, "GET", admin+"/after-sales", nil)
				require.Len(t, got.Compensations, count)
				if got.CanCompensate && got.Compensations[0].State == contract.CompensationApplied {
					break
				}
				require.True(t, time.Now().Before(deadline), "compensation delivery timed out")
				time.Sleep(50 * time.Millisecond)
			}
		}
		days := contract.CompensationInput{RequestID: rand.Text(), Reason: "维护补时", Days: 2, QuotaBytes: "0"}
		compensate(days, 1)
		days.Days++
		f.admin.request(t, "POST", admin+"/compensate", days, 409)
		quota := contract.CompensationInput{RequestID: rand.Text(), Reason: "流量补偿", QuotaBytes: "1073741824"}
		compensate(quota, 2)
		after := subscription()
		require.Equal(t, before.QuotaBytes+(1<<30), after.QuotaBytes)
		require.True(t, before.ExpiresAt.Time.Add(48*time.Hour).Equal(after.ExpiresAt.Time))
		require.Equal(t, before.Version+2, after.Version)
		history := fetch[contract.AfterSales](t, f.owner, "GET", user+"/after-sales", nil)
		require.False(t, history.CanCompensate)
		require.Len(t, history.Compensations, 2)
		for _, c := range history.Compensations {
			require.Nil(t, c.Reason)
			require.Equal(t, contract.CompensationApplied, c.State)
		}
		require.NotContains(t, string(f.owner.request(t, "GET", user+"/after-sales", nil, 200)), "reason")
		userEvents := fetch[contract.OrderEventPage](t, f.owner, "GET", user+"/events", nil)
		adminEvents := fetch[contract.OrderEventPage](t, f.admin, "GET", admin+"/events", nil)
		require.GreaterOrEqual(t, len(userEvents.Items), 2)
		require.GreaterOrEqual(t, len(adminEvents.Items), 4)
		for i := range 2 {
			require.Equal(t, "order.compensation_applied", userEvents.Items[i].Kind)
			require.Equal(t, "order.compensation_applied", adminEvents.Items[2*i].Kind)
			require.Equal(t, "order.compensated", adminEvents.Items[2*i+1].Kind)
		}

		// Stop the worker to keep a third credit pending past expiry.
		require.NoError(t, f.orders.Stop(t.Context()))
		quota.RequestID = rand.Text()
		pending := fetch[contract.AfterSales](t, f.admin, "POST", admin+"/compensate", quota)
		require.Len(t, pending.Compensations, 3)
		require.Equal(t, contract.CompensationPending, pending.Compensations[0].State)
		_, err := pool.ExecContext(t.Context(), "UPDATE subscriptions SET expires_at=$2 WHERE id=$1", o.SubscriptionID, time.Now().UTC().Add(-time.Hour))
		require.NoError(t, err)
		expired := fetch[contract.AfterSales](t, f.owner, "GET", user+"/after-sales", nil)
		require.Len(t, expired.Compensations, 3)
		require.Equal(t, contract.CompensationExpired, expired.Compensations[0].State)
		require.Equal(t, contract.CompensationApplied, expired.Compensations[1].State)
	})
}

func TestAfterSalesOverview(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		f := setupShop(t, pool)
		f.orders.SetPaymentOrigin(shopOrigin)
		key := configureFixtureAlipay(t, f, 1, true)
		o := f.purchase(t)
		trade := liveAlipayCheckout(t, f, o)
		notifyAlipay(t, f.guest, "", trade.signed(t, key, "TRADE_SUCCESS"), 200)
		o = awaitDelivery(t, f.owner, o)
		view := func(attention, refunds int, amount string) {
			t.Helper()
			stats := fetch[contract.AdminOverview](t, f.admin, "GET", "/api/admin/overview", nil)
			require.Equal(t, attention, stats.AttentionOrders)
			require.Equal(t, &refunds, stats.RefundCount)
			require.Equal(t, &amount, stats.RefundedMinor)
			require.Equal(t, 1, stats.PaidOrders)
			require.Equal(t, o.AmountMinor, stats.RevenueMinor)
		}
		view(0, 0, "0")
		f.owner.request(t, "POST", "/api/orders/"+o.ID+"/refund", contract.RefundInput{Action: contract.RefundRequest, Reason: "未使用申请退款"}, 200)
		view(1, 0, "0")
		// Inject the reporting states directly without authorizing a transfer.
		_, err := pool.ExecContext(ctx, "UPDATE order_refunds SET state='attention' WHERE order_id=$1", o.ID)
		require.NoError(t, err)
		view(1, 0, "0")
		_, err = pool.ExecContext(ctx, "UPDATE order_refunds SET state='refunded',live=false WHERE order_id=$1", o.ID)
		require.NoError(t, err)
		view(0, 0, "0")
		_, err = pool.ExecContext(ctx, "UPDATE order_refunds SET live=true WHERE order_id=$1", o.ID)
		require.NoError(t, err)
		view(0, 1, o.AmountMinor)
	})
}

func TestAfterSalesReviewEventVisibility(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		o := f.purchase(t)
		detail := rand.Text()
		for _, kind := range []string{"refund.requested", "refund.approved", "refund.attention", "refund.check", "refund.refunded"} {
			_, err := pool.ExecContext(t.Context(), "INSERT INTO audit_log(subject, action, detail) VALUES ($1,$2,$3)", o.ID, kind, detail)
			require.NoError(t, err)
		}
		kinds := func(b *browser, path string) []string {
			t.Helper()
			raw := b.request(t, "GET", path+o.ID+"/events", nil, 200)
			page := ticketResponse[orderEventsPayload](t, raw, detail)
			var result []string
			for _, event := range page.Items {
				result = append(result, event.Kind)
			}
			return result
		}
		require.Equal(t, []string{"refund.refunded", "refund.requested", "order.created"}, kinds(f.owner, "/api/orders/"))
		require.Equal(t, []string{"refund.refunded", "refund.check", "refund.attention", "refund.approved", "refund.requested", "order.created"}, kinds(f.admin, "/api/admin/orders/"))
	})
}

func TestAfterSalesInputValidation(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		path := "/api/admin/orders/" + f.purchase(t).ID
		for _, id := range []string{"%00", strings.Repeat("a", 129)} {
			f.owner.request(t, "GET", "/api/orders/"+id+"/after-sales", nil, 404)
			f.admin.request(t, "POST", "/api/admin/orders/"+id+"/refund", contract.RefundInput{Action: contract.RefundRequest, Reason: "不存在的订单"}, 404)
		}
		for _, body := range []any{
			json.RawMessage(`{"action":"request","reason":"测试","revision":0}`),
			json.RawMessage(`{"action":"request","reason":"测试","confirmLive":false}`),
			json.RawMessage(`{"action":"request","reason":"测试","revision":0,"confirmLive":null}`),
			json.RawMessage(`{"action":"approve","reason":"测试","revision":1,"confirmLive":false,"confirmLive":true}`),
			json.RawMessage(`{"action":"request","reason":"测试","revision":0,"confirmLive":false,"amountMinor":"1"}`),
			contract.RefundInput{Action: "refund", Reason: "测试"},
			contract.RefundInput{Action: contract.RefundRequest, Reason: "测试", Revision: -1},
			contract.RefundInput{Action: contract.RefundRequest, Reason: "测试", ConfirmLive: true},
			contract.RefundInput{Action: contract.RefundRequest, Reason: " 单 "},
			contract.RefundInput{Action: contract.RefundRequest, Reason: "第一行\n第二行"},
			contract.RefundInput{Action: contract.RefundRequest, Reason: strings.Repeat("字", 257)},
		} {
			f.admin.request(t, "POST", path+"/refund", body, 400)
		}
		for _, body := range []any{
			json.RawMessage(`{"requestId":"abcdefgh","days":1,"reason":"测试"}`),
			json.RawMessage(`{"requestId":"abcdefgh","days":0,"reason":"测试","quotaBytes":1073741824}`),
			json.RawMessage(`{"requestId":"abcdefgh","days":null,"reason":"测试","quotaBytes":"1073741824"}`),
			json.RawMessage(`{"requestId":"abcdefgh","days":1,"days":2,"reason":"测试","quotaBytes":"0"}`),
			contract.CompensationInput{RequestID: rand.Text(), Days: 366, QuotaBytes: "0", Reason: "测试"},
			contract.CompensationInput{RequestID: rand.Text(), Days: 1, QuotaBytes: "1073741824", Reason: "测试"},
		} {
			f.admin.request(t, "POST", path+"/compensate", body, 400)
		}
		for _, quota := range []string{"", "0", "+1073741824", "01073741824", "-1", "1", "1100585369600", "9223372036854775808"} {
			f.admin.request(t, "POST", path+"/compensate", contract.CompensationInput{RequestID: rand.Text(), QuotaBytes: quota, Reason: "测试"}, 400)
		}
	})
}
