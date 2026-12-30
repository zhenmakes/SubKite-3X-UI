// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/testdb"
)

const (
	shopOrigin         = "https://shop.example.test"
	alipaySettingsPath = "/api/admin/payments/alipay"
	alipayNotifyPath   = "/api/payments/alipay/notify"
)

// Keep the simulated provider's signing key out of the application.
func enableAlipay(t *testing.T, f shopFixture, revision int) *rsa.PrivateKey {
	t.Helper()
	app, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	provider, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	settings := fetch[contract.AlipaySettings](t, f.admin, "POST", alipaySettingsPath, contract.UpdateAlipaySettings{
		Revision: revision, Enabled: true, AppID: "123", SellerID: "456", Reason: "配置测试沙箱",
		PrivateKey:      new(base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PrivateKey(app))),
		AlipayPublicKey: new(base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PublicKey(&provider.PublicKey))),
	})
	require.Equal(t, revision+1, settings.Revision)
	require.True(t, settings.Enabled && settings.HasKeys)
	return provider
}

type alipayTrade struct {
	Number string `json:"out_trade_no"`
	Amount string `json:"total_amount"`
}

func checkout(t *testing.T, f shopFixture, o contract.Order) alipayTrade {
	t.Helper()
	target := fetch[contract.Checkout](t, f.owner, "POST", "/api/orders/"+o.ID+"/checkout", nil)
	// Inspect the redirect locally. Never follow it.
	u, err := url.Parse(target.URL)
	require.True(t, err == nil)
	query := u.Query()
	u.RawQuery = ""
	require.Equal(t, "https://openapi-sandbox.dl.alipaydev.com/gateway.do", u.String())
	require.Equal(t, "alipay.trade.page.pay", query.Get("method"))
	require.Equal(t, "123", query.Get("app_id"))
	require.Equal(t, "RSA2", query.Get("sign_type"))
	require.NotEmpty(t, query.Get("sign"))
	require.Equal(t, shopOrigin+alipayNotifyPath, query.Get("notify_url"))
	require.Equal(t, shopOrigin+"/orders?alipay=return&order="+o.ID, query.Get("return_url"))
	var trade alipayTrade
	require.NoError(t, json.Unmarshal([]byte(query.Get("biz_content")), &trade))
	require.Len(t, trade.Number, 32)
	fen, err := strconv.ParseInt(o.AmountMinor, 10, 64)
	require.NoError(t, err)
	require.Equal(t, fmt.Sprintf("%d.%02d", fen/100, fen%100), trade.Amount)
	return trade
}

func (trade alipayTrade) signed(t *testing.T, key *rsa.PrivateKey, status string) url.Values {
	t.Helper()
	form := url.Values{
		"app_id": {"123"}, "seller_id": {"456"}, "subject": {"测试订单 + 1"},
		"out_trade_no": {trade.Number}, "total_amount": {trade.Amount},
		"trade_no": {"T" + trade.Number}, "trade_status": {status},
	}
	// Alipay signs sorted, decoded fields, excluding sign and sign_type.
	raw, err := url.QueryUnescape(form.Encode())
	require.NoError(t, err)
	hash := sha256.Sum256([]byte(raw))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, hash[:])
	require.NoError(t, err)
	form.Set("sign_type", "RSA2")
	form.Set("sign", base64.StdEncoding.EncodeToString(signature))
	return form
}

func notifyAlipay(t *testing.T, guest *browser, query string, form url.Values, status int) {
	t.Helper()
	res, err := guest.client.PostForm(guest.origin+alipayNotifyPath+query, form)
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, status, res.StatusCode)
	require.Equal(t, "text/plain; charset=utf-8", res.Header.Get("Content-Type"))
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	if status == 200 {
		require.Equal(t, "success", string(body))
	} else {
		require.Equal(t, "failure", string(body))
	}
}

func TestAlipayCheckoutAndDelivery(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		f.orders.SetPaymentOrigin(shopOrigin)
		o := f.purchase(t)
		path := "/api/orders/" + o.ID
		f.owner.request(t, "POST", path+"/checkout", nil, 409)
		f.owner.request(t, "POST", path+"/check-payment", nil, 404)
		key := enableAlipay(t, f, 1)
		require.Equal(t, new(true), fetch[contract.SiteSettings](t, f.guest, "GET", "/api/site", nil).AlipaySandbox)
		other := newBrowser(t, f.owner.origin)
		register(t, other)
		for _, action := range []string{"/checkout", "/check-payment"} {
			f.guest.request(t, "POST", path+action, nil, 401)
			other.request(t, "POST", path+action, nil, 404)
		}
		trade := checkout(t, f, o)
		require.Equal(t, trade, checkout(t, f, o))
		// The cooldown must be enforced before sending a request to the provider.
		_, err := pool.ExecContext(t.Context(), "UPDATE alipay_attempts SET last_query_at=$1 WHERE order_id=$2", time.Now().Unix(), o.ID)
		require.NoError(t, err)
		f.owner.request(t, "POST", path+"/check-payment", nil, 429)
		f.admin.request(t, "POST", grantPath(o.ID), grantInput(grantReason, false), 409)

		// An in-flight order remains bound to the original provider key.
		replacement := enableAlipay(t, f, 2)
		f.owner.request(t, "POST", path+"/checkout", nil, 409)
		notifyAlipay(t, f.guest, "", trade.signed(t, replacement, "TRADE_SUCCESS"), 400)
		f.admin.request(t, "POST", alipaySettingsPath, contract.UpdateAlipaySettings{
			Revision: 3, Enabled: false, AppID: "123", SellerID: "456", Reason: "停用测试沙箱",
		}, 200)
		require.Nil(t, fetch[contract.SiteSettings](t, f.guest, "GET", "/api/site", nil).AlipaySandbox)
		f.owner.request(t, "POST", "/api/orders/"+f.purchase(t).ID+"/checkout", nil, 409)

		paid := trade.signed(t, key, "TRADE_SUCCESS")
		f.guest.request(t, "GET", alipayNotifyPath, nil, 405)
		f.guest.request(t, "POST", alipayNotifyPath, paid, 400)
		f.admin.request(t, "POST", alipayNotifyPath, paid, 404)
		notifyAlipay(t, f.guest, "?trade_status=TRADE_SUCCESS", paid, 400)
		bad := trade.signed(t, key, "TRADE_SUCCESS")
		bad.Set("total_amount", "0.01")
		notifyAlipay(t, f.guest, "", bad, 400)
		bad = trade.signed(t, key, "TRADE_SUCCESS")
		bad.Add("out_trade_no", trade.Number)
		notifyAlipay(t, f.guest, "", bad, 400)
		notifyAlipay(t, f.guest, "", trade.signed(t, key, "WAIT_BUYER_PAY"), 200)
		o.AlipayAttempt = new(true)
		require.Equal(t, o, fetch[contract.Order](t, f.owner, "GET", path, nil))
		require.Empty(t, fetch[[]contract.Subscription](t, f.owner, "GET", "/api/subscriptions", nil))

		t.Run("concurrent notifications", func(t *testing.T) {
			for range 3 {
				t.Run("paid", func(t *testing.T) {
					t.Parallel()
					notifyAlipay(t, f.guest, "", paid, 200)
				})
			}
		})
		delivered := awaitDelivery(t, f.owner, o)
		notifyAlipay(t, f.guest, "", trade.signed(t, key, "TRADE_FINISHED"), 200)
		// Once paid, the owner can check the order without contacting the gateway.
		other.request(t, "POST", path+"/check-payment", nil, 404)
		require.Equal(t, delivered, fetch[contract.Order](t, f.owner, "POST", path+"/check-payment", nil))
		require.Equal(t, delivered.SubscriptionID, onlySubscription(t, f.owner).ID)
		require.Nil(t, delivered.Gifted)
		require.Zero(t, delivered.ReviewPending)
		events, _ := orderEvents(t, f, o.ID, "", trade.Number, paid.Get("sign"))
		require.Equal(t, []string{"delivery.delivered", "payment.applied", "payment.alipay_checkout", "order.created"}, events)
		var receipts, entitlements int
		require.NoError(t, pool.QueryRowContext(t.Context(), `SELECT
			(SELECT COUNT(*) FROM payment_events WHERE order_id=$1),
			(SELECT COUNT(*) FROM entitlements WHERE order_id=$1)`, o.ID).Scan(&receipts, &entitlements))
		require.Equal(t, 1, receipts)
		require.Equal(t, 1, entitlements)
		overview := fetch[contract.AdminOverview](t, f.admin, "GET", "/api/admin/overview", nil)
		require.Equal(t, 1, overview.ActiveSubscriptions)
		require.Zero(t, overview.PaidOrders)
		require.Equal(t, "0", overview.RevenueMinor)
	})
}

func TestAlipayExpiryAndReview(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		f.orders.SetPaymentOrigin(shopOrigin)
		key := enableAlipay(t, f, 1)
		expiring := f.purchase(t)
		for _, ttl := range []time.Duration{30 * time.Second, -time.Hour} {
			_, err := pool.ExecContext(t.Context(), "UPDATE orders SET pay_before=$1 WHERE id=$2", time.Now().UTC().Add(ttl), expiring.ID)
			require.NoError(t, err)
			f.owner.request(t, "POST", "/api/orders/"+expiring.ID+"/checkout", nil, 409)
		}

		for _, code := range []string{"cancelled", "amount"} {
			o := f.purchase(t)
			path := "/api/orders/" + o.ID
			trade := checkout(t, f, o)
			if code == "cancelled" {
				f.owner.request(t, "POST", path+"/cancel", nil, 200)
			} else {
				trade.Amount = "0.01"
			}
			form := trade.signed(t, key, "TRADE_SUCCESS")
			for range 2 {
				notifyAlipay(t, f.guest, "", form, 200)
			}
			got := fetch[contract.Order](t, f.owner, "GET", path, nil)
			require.Equal(t, "review", got.Status)
			require.Equal(t, 1, got.ReviewPending)
			require.Empty(t, got.SubscriptionID)
			f.owner.request(t, "POST", path+"/checkout", nil, 409)
			page := fetch[contract.PaymentReviewPage](t, f.admin, "GET", reviewsPath+"?orderId="+o.ID, nil)
			require.Len(t, page.Items, 1)
			require.Equal(t, code, page.Items[0].Code)
			require.Equal(t, new(true), page.Items[0].AlipaySandbox)
		}
		require.Empty(t, fetch[[]contract.Subscription](t, f.owner, "GET", "/api/subscriptions", nil))
	})
}
