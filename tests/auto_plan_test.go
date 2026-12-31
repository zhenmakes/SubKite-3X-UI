// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"crypto/rand"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/adapters/demopanel"
	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/testdb"
)

// The panel handles one synthetic subscriber. Checkout only generates a
// signed redirect. All callbacks and downloads stay on the local HTTP sites.
func autoPlanShop(t *testing.T, pool *db.DB) (shopFixture, contract.Panel, *downloadPanel) {
	t.Helper()
	input := panelInput()
	setup, _, seed := inventoryFixture(t, pool, input)
	panel := seed()
	key, err := pool.AppSecret(t.Context())
	require.NoError(t, err)
	memory := &downloadPanel{token: *input.Token}
	service, err := commerce.New(pool, demopanel.Panel{Pool: pool}, key, true)
	require.NoError(t, err)
	service.EnableXUIDelivery(panel.ID, memory)
	service.SetPaymentOrigin(shopOrigin)
	startWorker(t, service)
	userURL, adminURL := shopOrigins(t, pool, service, key)
	admin, owner := newBrowser(t, adminURL), newBrowser(t, userURL)
	admin.client.Jar = setup.client.Jar
	f := shopFixture{admin, owner, newBrowser(t, userURL), register(t, owner), service}
	for i, code := range []string{"QA", "QB"} {
		line := lineInput(code, "线路"+code)
		line["panelId"], line["inboundId"], line["panelRevision"] = panel.ID, 10+i, panel.Revision
		got := fetch[contract.AdminLine](t, admin, "POST", linesPath, line)
		require.Equal(t, new(true), got.AutoDelivery)
	}
	return f, panel, memory
}

func autoPlanOrder(t *testing.T, f shopFixture, plan contract.AdminPlan) contract.Order {
	t.Helper()
	order := fetch[contract.Order](t, f.owner, "POST", "/api/orders", contract.Purchase{
		PlanID: plan.ID, Kind: "purchase", RequestID: rand.Text(), PlanRevision: &plan.Revision,
	})
	require.Equal(t, new(true), order.AutoDelivery)
	require.Equal(t, new(true), order.XuiDelivery)
	require.Nil(t, order.XuiTestPanel)
	return order
}

func TestAutoPlanCatalog(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f, panel, _ := autoPlanShop(t, pool)
		admin := f.admin
		panels := fetch[[]contract.Panel](t, admin, "GET", panelsPath, nil)
		require.Len(t, panels, 1)
		require.Equal(t, new(true), panels[0].AutoDelivery)
		require.Equal(t, new(true), adminLine(t, admin, "QA").AutoDelivery)
		require.Nil(t, adminLine(t, admin, "JP").AutoDelivery)
		bad := linePlan("QA", "JP")
		bad["autoDelivery"] = true
		admin.request(t, "POST", plansPath, bad, 409)
		bad["active"] = false
		admin.request(t, "POST", plansPath, bad, 409)

		body := linePlan("QB", "QA")
		base := fetch[contract.AdminPlan](t, admin, "POST", plansPath, body)
		require.Nil(t, base.AutoDelivery)
		path := plansPath + "/" + base.ID
		body["autoDelivery"], body["revision"] = true, base.Revision
		plan := fetch[contract.AdminPlan](t, admin, "POST", path, body)
		require.Equal(t, new(true), plan.AutoDelivery)
		require.NotEqual(t, plan.Revision, base.Revision)
		admin.request(t, "POST", path, body, 409)
		body["revision"] = plan.Revision
		delete(body, "autoDelivery")
		admin.request(t, "POST", path, body, 409) // An older client must not downgrade the plan.
		unbind := lineInput("QA", "线路QA")
		unbind["revision"] = adminLine(t, admin, "QA").Revision
		admin.request(t, "POST", linesPath+"/QA", unbind, 409)
		require.Equal(t, plan, adminPlan(t, admin, plan.ID))

		public := func(guest *browser) bool {
			t.Helper()
			raw := guest.request(t, "GET", "/api/plans", nil, 200)
			plans := ticketResponse[[]contract.Plan](t, raw, panel.ID, panel.Name, "inboundId", "lineCodes")
			for _, p := range plans {
				if p.ID == plan.ID {
					require.Equal(t, new(true), p.AutoDelivery)
					return true
				}
			}
			return false
		}
		require.True(t, public(f.guest))
		o := autoPlanOrder(t, f, plan)
		orders := fetch[[]contract.Order](t, admin, "GET", "/api/admin/orders", nil)
		require.Len(t, orders, 1)
		require.Nil(t, orders[0].XuiTestPanel)
		admin.request(t, "POST", grantPath(o.ID), grantInput("拒绝本地降级", false), 409)
		admin.request(t, "POST", grantPath(o.ID), grantInput("确认免费开通", true), 200)
		delivered := awaitDelivery(t, f.owner, o)
		require.Equal(t, new(true), delivered.Gifted)
		require.Equal(t, new(true), onlySubscription(t, f.owner).AutoDelivery)

		// A restarted instance without automatic delivery must still let
		// staff take the plan off sale. Publishing requires a fresh check.
		key, err := pool.AppSecret(t.Context())
		require.NoError(t, err)
		inactive, err := commerce.New(pool, demopanel.Panel{Pool: pool}, key, false)
		require.NoError(t, err)
		userURL, adminURL := shopOrigins(t, pool, inactive, key)
		offline := newBrowser(t, adminURL)
		offline.client.Jar = admin.client.Jar
		stale := newBrowser(t, userURL)
		stale.client.Jar = f.owner.client.Jar
		require.False(t, public(stale))
		rejected := stale.request(t, "POST", "/api/orders", contract.Purchase{
			Kind: "purchase", RequestID: rand.Text(), PlanID: plan.ID, PlanRevision: &plan.Revision,
		}, 409)
		require.Equal(t, "auto_delivery_unavailable", ticketResponse[contract.Error](t, rejected).Code)
		body["active"], body["autoDelivery"] = false, true
		hidden := fetch[contract.AdminPlan](t, offline, "POST", path, body)
		require.False(t, hidden.Active)
		require.Equal(t, new(true), hidden.AutoDelivery)
		body["active"], body["revision"] = true, hidden.Revision
		offline.request(t, "POST", path, body, 409)
	})
}

func TestAutoPlanStripeCheckout(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		g := installStripeGateway(t, pool)
		f, _, _ := autoPlanShop(t, pool)
		body := linePlan("QA", "QB")
		body["autoDelivery"] = true
		plan := fetch[contract.AdminPlan](t, f.admin, "POST", plansPath, body)
		f.admin.request(t, "POST", stripeSettingsPath, contract.UpdateStripeSettings{
			Revision: 1, Enabled: true, APIKey: &g.key, WebhookSecret: &g.secret, Reason: "测试支付环境隔离",
		}, 200)
		window := func(o contract.Order) time.Duration {
			t.Helper()
			start, err := time.Parse(time.RFC3339Nano, o.CreatedAt)
			require.NoError(t, err)
			end, err := time.Parse(time.RFC3339Nano, o.PayBefore)
			require.NoError(t, err)
			return end.Sub(start)
		}
		first := autoPlanOrder(t, f, plan)
		require.Equal(t, 15*time.Minute, window(first))
		f.owner.request(t, "POST", "/api/orders/"+first.ID+"/checkout?method=stripe", nil, 409)
		g.live = true
		g.key = "rk_" + "live_" + rand.Text()
		g.secret = "whsec_" + rand.Text()
		g.session = "cs_live_" + rand.Text()
		f.admin.request(t, "POST", stripeSettingsPath, contract.UpdateStripeSettings{
			Revision: 2, Enabled: true, Sandbox: new(false), ConfirmLive: new(true), APIKey: &g.key, WebhookSecret: &g.secret, Reason: "隔离验证正式交易",
		}, 200)
		o := autoPlanOrder(t, f, plan)
		require.Equal(t, time.Hour, window(o))
		g.steps <- stripeStep{method: "POST", order: o, body: g.sessionBody(o, "open", "unpaid")}
		f.owner.request(t, "POST", "/api/orders/"+o.ID+"/checkout?method=stripe&live=true", nil, 200)
		paid := g.sessionBody(o, "complete", "paid")
		g.steps <- stripeStep{method: "GET", body: paid}
		notifyStripe(t, f.guest, g.event("completed", paid), 200)
		completed := awaitDelivery(t, f.owner, o)
		require.Equal(t, new(true), completed.AutoDelivery)
		require.Equal(t, new(true), completed.PaymentLive)
	})
}

func TestAutoPlanSignedPayment(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f, panel, memory := autoPlanShop(t, pool)
		body := linePlan("QB", "QA")
		body["autoDelivery"] = true
		plan := fetch[contract.AdminPlan](t, f.admin, "POST", plansPath, body)
		o := autoPlanOrder(t, f, plan)
		sandboxKey := enableAlipay(t, f, 1)
		start := "/api/orders/" + o.ID + "/checkout?method=desktop"
		f.owner.request(t, "POST", start, nil, 409)
		f.owner.request(t, "POST", start+"&live=true", nil, 409)
		require.Nil(t, fetch[contract.Order](t, f.owner, "GET", "/api/orders/"+o.ID, nil).AlipayAttempt)
		liveKey := configureFixtureAlipay(t, f, 2, true)
		trade := liveAlipayCheckout(t, f, o)
		notifyAlipay(t, f.guest, "", trade.signed(t, sandboxKey, "TRADE_SUCCESS"), 400)
		require.Empty(t, fetch[[]contract.Subscription](t, f.owner, "GET", "/api/subscriptions", nil))

		// A later plan edit cannot downgrade an already quoted order.
		body["autoDelivery"], body["revision"] = false, plan.Revision
		f.admin.request(t, "POST", plansPath+"/"+plan.ID, body, 200)
		for range 2 {
			notifyAlipay(t, f.guest, "", trade.signed(t, liveKey, "TRADE_SUCCESS"), 200)
		}
		delivered := awaitDelivery(t, f.owner, o)
		require.Equal(t, new(true), delivered.PaymentLive)
		require.Equal(t, new(true), delivered.AutoDelivery)
		sub := onlySubscription(t, f.owner)
		require.Equal(t, delivered.SubscriptionID, sub.ID)
		require.Equal(t, new(true), sub.AutoDelivery)
		require.Equal(t, new(true), sub.XuiDelivery)
		require.Equal(t, 1, sub.Version)
		events, _ := orderEvents(t, f, o.ID, "", panel.ID, panel.Name, "inboundId")
		require.Contains(t, events, "order.xui_auto")
		require.Contains(t, events, "payment.applied")
		checkLiveRevenue(t, f, o)
		memory.mu.Lock()
		target, writes := memory.client, slices.Clone(memory.writes)
		memory.mu.Unlock()
		require.Equal(t, []bool{false, true}, writes)
		require.Equal(t, []int{11, 10}, target.InboundIDs)
		link := issue(t, f.owner, sub.ID, f.creds.Password)
		require.Equal(t, 200, readXUIDownload(t.Context(), f.guest, link).status)
	})
}
