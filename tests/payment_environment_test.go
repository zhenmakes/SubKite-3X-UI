// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/testdb"
)

// Live fixtures only inspect locally signed redirects or use stripeShop's
// in-process transport. No redirect is followed and no real keys are used.
func liveAlipayCheckout(t *testing.T, f shopFixture, o contract.Order) alipayTrade {
	t.Helper()
	start := "/api/orders/" + o.ID + "/checkout?method=desktop"
	f.owner.request(t, "POST", start, nil, 409)
	f.owner.request(t, "POST", start+"&live=false", nil, 409)
	got := fetch[contract.Checkout](t, f.owner, "POST", start+"&live=true", nil)
	require.Equal(t, new(true), got.Live)
	require.NotNil(t, got.URL)
	u, err := url.Parse(*got.URL)
	require.True(t, err == nil)
	params := u.Query()
	u.RawQuery = ""
	require.Equal(t, "https://openapi.alipay.com/gateway.do", u.String())
	require.Equal(t, shopOrigin+alipayNotifyPath, params.Get("notify_url"))
	require.NotEmpty(t, params.Get("sign"))
	var trade alipayTrade
	require.NoError(t, json.Unmarshal([]byte(params.Get("biz_content")), &trade))
	require.Len(t, trade.Number, 32)
	return trade
}

func checkLiveRevenue(t *testing.T, f shopFixture, o contract.Order) {
	t.Helper()
	orders := fetch[[]contract.Order](t, f.admin, "GET", "/api/admin/orders", nil)
	var found bool
	for _, row := range orders {
		if row.ID == o.ID {
			found = true
			require.Equal(t, new(true), row.PaymentLive)
		}
	}
	require.True(t, found)
	stats := fetch[contract.AdminOverview](t, f.admin, "GET", "/api/admin/overview", nil)
	require.Equal(t, 1, stats.PaidOrders)
	require.Equal(t, o.AmountMinor, stats.RevenueMinor)
}

// Renewal and top-up requests inherit the subscription's original payment
// environment even when the administrator has since changed the channel.
func checkEnvironmentBoundary(t *testing.T, f shopFixture, subID string, targetLive bool, method string) {
	t.Helper()
	for _, kind := range []string{"renew", "topup"} {
		o := fetch[contract.Order](t, f.owner, "POST", "/api/orders", contract.Purchase{
			PlanID: "duo", Kind: kind, SubscriptionID: &subID, RequestID: rand.Text(),
		})
		require.Equal(t, &targetLive, o.TargetLive)
		path := "/api/orders/" + o.ID
		start := path + "/checkout?method=" + method
		if !targetLive {
			start += "&live=true"
		}
		f.owner.request(t, "POST", start, nil, 409)
		got := fetch[contract.Order](t, f.owner, "GET", path, nil)
		require.Nil(t, got.AlipayAttempt)
		require.Nil(t, got.StripeAttempt)
	}
}

func TestAlipayPaymentEnvironment(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		f.orders.SetPaymentOrigin(shopOrigin)
		sandboxKey := enableAlipay(t, f, 1)
		testOrder := f.purchase(t)
		sandboxTrade := checkout(t, f, testOrder, "desktop")

		// Keep the app and seller IDs identical so that only the revision
		// distinguishes the two signing keys.
		app, err := rsa.GenerateKey(rand.Reader, 2048)
		require.NoError(t, err)
		liveKey, err := rsa.GenerateKey(rand.Reader, 2048)
		require.NoError(t, err)
		change := contract.UpdateAlipaySettings{
			Revision: 2, Enabled: true, Sandbox: new(false), AppID: "123", SellerID: "456", Reason: "验证切换到正式环境",
			PrivateKey:      new(base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PrivateKey(app))),
			AlipayPublicKey: new(base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PublicKey(&liveKey.PublicKey))),
		}
		f.admin.request(t, "POST", alipaySettingsPath, change, 400)
		change.ConfirmLive = new(true)
		live := fetch[contract.AlipaySettings](t, f.admin, "POST", alipaySettingsPath, change)
		require.Equal(t, new(false), live.Sandbox)
		require.NotNil(t, live.Alternate)
		require.True(t, live.Alternate.HasKeys)
		site := fetch[contract.SiteSettings](t, f.guest, "GET", "/api/site", nil)
		require.Equal(t, new(true), site.AlipayLive)
		require.Nil(t, site.AlipaySandbox)

		// A sandbox callback while live is active must never count as revenue.
		notifyAlipay(t, f.guest, "", sandboxTrade.signed(t, liveKey, "TRADE_SUCCESS"), 400)
		notifyAlipay(t, f.guest, "", sandboxTrade.signed(t, sandboxKey, "TRADE_SUCCESS"), 200)
		sandboxOrder := awaitDelivery(t, f.owner, testOrder)
		require.Nil(t, sandboxOrder.PaymentLive)
		checkEnvironmentBoundary(t, f, sandboxOrder.SubscriptionID, false, "desktop")
		require.Zero(t, fetch[contract.AdminOverview](t, f.admin, "GET", "/api/admin/overview", nil).PaidOrders)

		o := f.purchase(t)
		trade := liveAlipayCheckout(t, f, o)
		late := f.purchase(t)
		lateTrade := liveAlipayCheckout(t, f, late)
		f.owner.request(t, "POST", "/api/orders/"+late.ID+"/cancel", nil, 200)
		restore := contract.UpdateAlipaySettings{Revision: live.Revision, Enabled: true, AppID: "123", SellerID: "456", Reason: "恢复沙箱环境"}
		f.admin.request(t, "POST", alipaySettingsPath, restore, 400)
		restore.Sandbox = new(true)
		saved := fetch[contract.AlipaySettings](t, f.admin, "POST", alipaySettingsPath, restore)
		require.True(t, saved.HasKeys)
		require.Equal(t, new(true), saved.Sandbox)
		notifyAlipay(t, f.guest, "", trade.signed(t, sandboxKey, "TRADE_SUCCESS"), 400)
		notifyAlipay(t, f.guest, "", trade.signed(t, liveKey, "TRADE_SUCCESS"), 200)
		got := awaitDelivery(t, f.owner, o)
		require.Equal(t, new(true), got.AlipayAttempt)
		require.Equal(t, new(true), got.PaymentLive)
		checkEnvironmentBoundary(t, f, got.SubscriptionID, true, "desktop")

		notifyAlipay(t, f.guest, "", lateTrade.signed(t, liveKey, "TRADE_SUCCESS"), 200)
		page := fetch[contract.PaymentReviewPage](t, f.admin, "GET", reviewsPath+"?orderId="+late.ID, nil)
		require.Len(t, page.Items, 1)
		require.Equal(t, new(true), page.Items[0].AlipayLive)
		require.Nil(t, page.Items[0].AlipaySandbox)
		require.Equal(t, "cancelled", page.Items[0].Code)
		checkLiveRevenue(t, f, o)
	})
}

func TestStripePaymentEnvironment(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f, g := stripeShop(t, pool)
		o := f.purchase(t)
		path := "/api/orders/" + o.ID
		start := path + "/checkout?method=stripe"
		// A live request against a sandbox setting must not reserve an attempt.
		f.owner.request(t, "POST", start+"&live=true", nil, 409)
		sandboxSecret := g.secret
		g.live = true
		g.key = "rk_" + "live_" + rand.Text()
		g.secret = "whsec_" + rand.Text()
		g.session = "cs_live_" + rand.Text()
		change := contract.UpdateStripeSettings{
			Revision: 2, Enabled: true, Sandbox: new(false), ConfirmLive: new(true),
			APIKey: &g.key, WebhookSecret: &g.secret, Reason: "验证切换到正式环境",
		}
		live := fetch[contract.StripeSettings](t, f.admin, "POST", stripeSettingsPath, change)
		require.Equal(t, new(false), live.Sandbox)
		require.NotNil(t, live.Alternate)
		require.True(t, live.Alternate.HasKey && live.Alternate.HasWebhookSecret)
		site := fetch[contract.SiteSettings](t, f.guest, "GET", "/api/site", nil)
		require.Equal(t, new(true), site.StripeLive)
		require.Nil(t, site.StripeSandbox)
		f.owner.request(t, "POST", start, nil, 409)
		f.owner.request(t, "POST", start+"&live=false", nil, 409)
		f.owner.request(t, "POST", start+"&live=true&live=true", nil, 400)
		require.Nil(t, fetch[contract.Order](t, f.owner, "GET", path, nil).StripeAttempt)
		g.steps <- stripeStep{method: "POST", order: o, body: g.sessionBody(o, "open", "unpaid")}
		target := fetch[contract.Checkout](t, f.owner, "POST", start+"&live=true", nil)
		require.Equal(t, new(true), target.Live)
		require.True(t, target.URL != nil && *target.URL == "https://checkout.stripe.com/c/pay/"+g.session)
		restore := contract.UpdateStripeSettings{Revision: live.Revision, Enabled: true, Reason: "恢复沙箱环境"}
		f.admin.request(t, "POST", stripeSettingsPath, restore, 400)
		restore.Sandbox = new(true)
		saved := fetch[contract.StripeSettings](t, f.admin, "POST", stripeSettingsPath, restore)
		require.True(t, saved.HasKey && saved.HasWebhookSecret)
		require.Equal(t, new(true), saved.Sandbox)
		site = fetch[contract.SiteSettings](t, f.guest, "GET", "/api/site", nil)
		require.Equal(t, new(true), site.StripeSandbox)
		require.Nil(t, site.StripeLive)

		// Both the manual lookup and webhook recheck must still use the
		// live API key. The current sandbox signing key must not work.
		paid := g.sessionBody(o, "complete", "paid")
		wrong := *g
		wrong.secret = sandboxSecret
		notifyStripe(t, f.guest, wrong.event("completed", paid), 400)
		g.steps <- stripeStep{method: "GET", body: paid}
		got := fetch[contract.Order](t, f.owner, "POST", path+"/check-payment", nil)
		require.Equal(t, new(true), got.StripeAttempt)
		require.Equal(t, new(true), got.PaymentLive)
		g.steps <- stripeStep{method: "GET", body: paid}
		notifyStripe(t, f.guest, g.event("completed", paid), 200)
		delivered := awaitDelivery(t, f.owner, o)
		require.Equal(t, new(true), delivered.PaymentLive)
		checkEnvironmentBoundary(t, f, delivered.SubscriptionID, true, "stripe")
		checkLiveRevenue(t, f, o)
	})
}
