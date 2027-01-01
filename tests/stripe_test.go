// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	sdk "github.com/stripe/stripe-go/v87"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/testdb"
)

const (
	stripeSettingsPath = "/api/admin/payments/stripe"
	stripeWebhookPath  = "/api/payments/stripe/webhook"
)

type stripeStep struct {
	method, body string
	order        contract.Order
	requestID    string
}

type stripeGateway struct {
	t                            *testing.T
	pool                         *db.DB
	key, secret, session, intent string
	live                         bool
	steps                        chan stripeStep
}

// The browsers use their own loopback-only transports. Install this before
// starting either server and restore it after both have stopped. Never forward
// SDK traffic, even on an unexpected host or unplanned retry.
func installStripeGateway(t *testing.T, pool *db.DB) *stripeGateway {
	t.Helper()
	g := &stripeGateway{
		t: t, pool: pool, key: "rk_test_" + rand.Text(), secret: "whsec_" + rand.Text(),
		session: "cs_test_" + rand.Text(), intent: "pi_" + rand.Text(), steps: make(chan stripeStep, 8),
	}
	old := http.DefaultTransport
	http.DefaultTransport = g
	t.Cleanup(func() {
		http.DefaultTransport = old
		require.Empty(t, g.steps, "missing Stripe requests")
	})
	return g
}

func stripeShop(t *testing.T, pool *db.DB) (shopFixture, *stripeGateway) {
	t.Helper()
	g := installStripeGateway(t, pool)
	f := setupShop(t, pool)
	f.orders.SetPaymentOrigin(shopOrigin)
	settings := fetch[contract.StripeSettings](t, f.admin, "POST", stripeSettingsPath, contract.UpdateStripeSettings{
		Revision: 1, Enabled: true, APIKey: &g.key, WebhookSecret: &g.secret, Reason: "启用测试收银台",
	})
	require.True(t, settings.Enabled && settings.HasKey && settings.HasWebhookSecret)
	require.Equal(t, 2, settings.Revision)
	require.Equal(t, shopOrigin+stripeWebhookPath, settings.WebhookURL)
	require.Equal(t, new(true), fetch[contract.SiteSettings](t, f.guest, "GET", "/api/site", nil).StripeSandbox)
	return f, g
}

func (g *stripeGateway) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		defer r.Body.Close()
	}
	var step stripeStep
	select {
	case step = <-g.steps:
	default:
		g.t.Error("unexpected outbound request")
		return nil, errors.New("no planned request")
	}
	target := "https://api.stripe.com/v1/checkout/sessions"
	if step.method == http.MethodGet {
		target += "/" + g.session
	}
	if r.Method != step.method || r.URL.String() != target || r.Header.Get("Authorization") != "Bearer "+g.key {
		g.t.Error("unexpected Stripe method, target or test key")
		return nil, errors.New("unexpected test request")
	}
	if step.method == http.MethodPost {
		key := r.Header.Get("Idempotency-Key")
		// Even the first request must see the committed key. This also
		// catches network I/O inside SQLite's single-connection transaction.
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		var reserved string
		if err := g.pool.QueryRowContext(ctx, "SELECT request_id FROM stripe_attempts WHERE order_id=$1", step.order.ID).Scan(&reserved); err != nil || reserved != key {
			g.t.Error("missing durable idempotency key")
			return nil, errors.New("unbound payment")
		}
		deadline, err := time.Parse(time.RFC3339Nano, step.order.PayBefore)
		back := shopOrigin + "/orders?stripe=return&order=" + step.order.ID
		if err != nil || r.ParseForm() != nil || key == "" || (step.requestID != "" && key != step.requestID) ||
			r.PostForm.Get("client_reference_id") != step.order.ID || r.PostForm.Get("mode") != "payment" ||
			r.PostForm.Get("success_url") != back || r.PostForm.Get("cancel_url") != back ||
			r.PostForm.Get("line_items[0][price_data][unit_amount]") != step.order.AmountMinor ||
			r.PostForm.Get("line_items[0][price_data][currency]") != "cny" ||
			r.PostForm.Get("expires_at") != strconv.FormatInt(deadline.Unix(), 10) {
			g.t.Error("incorrect order, idempotency key, return address or pricing")
			return nil, errors.New("invalid test request")
		}
	}
	if step.body == "" {
		return nil, context.DeadlineExceeded
	}
	return &http.Response{
		StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(step.body)),
		Header: http.Header{"Content-Type": {"application/json"}},
	}, nil
}

func (g *stripeGateway) sessionBody(o contract.Order, status, payment string) string {
	deadline, _ := time.Parse(time.RFC3339Nano, o.PayBefore)
	intent := "null"
	if status == "complete" {
		intent = strconv.Quote(g.intent)
	}
	return fmt.Sprintf(`{"object":"checkout.session","id":%q,"livemode":%t,"mode":"payment",
		"client_reference_id":%q,"currency":"cny","amount_total":%s,"expires_at":%d,
		"url":"https://checkout.stripe.com/c/pay/%s","status":%q,"payment_status":%q,"payment_intent":%s}`,
		g.session, g.live, o.ID, o.AmountMinor, deadline.Unix(), g.session, status, payment, intent)
}

func (g *stripeGateway) event(kind, session string) *sdk.SignedPayload {
	body := fmt.Sprintf(`{"object":"event","id":"evt_%s","type":"checkout.session.%s","api_version":%q,
		"livemode":%t,"created":%d,"data":{"object":%s}}`, rand.Text(), kind, sdk.APIVersion, g.live, time.Now().Unix(), session)
	return sdk.GenerateTestSignedPayload(&sdk.UnsignedPayload{Payload: []byte(body), Secret: g.secret, Timestamp: time.Now()})
}

func notifyStripe(t *testing.T, b *browser, event *sdk.SignedPayload, status int) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), "POST", b.origin+stripeWebhookPath, bytes.NewReader(event.Payload))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Stripe-Signature", event.Header)
	res, err := b.client.Do(req)
	require.True(t, err == nil, "failed to send local event")
	defer res.Body.Close()
	require.Equal(t, status, res.StatusCode)
}

func TestStripeCheckoutAndDelivery(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f, g := stripeShop(t, pool)
		enableAlipay(t, f, 1)
		o := f.purchase(t)
		path := "/api/orders/" + o.ID
		start := path + "/checkout?method=stripe"
		check := path + "/check-payment"
		created, err := time.Parse(time.RFC3339Nano, o.CreatedAt)
		require.NoError(t, err)
		expires, err := time.Parse(time.RFC3339Nano, o.PayBefore)
		require.NoError(t, err)
		require.Equal(t, time.Hour, expires.Sub(created))
		other := newBrowser(t, f.owner.origin)
		register(t, other)
		for _, target := range []string{start, check} {
			f.guest.request(t, "POST", target, nil, 401)
			other.request(t, "POST", target, nil, 404)
		}

		// Timeout after sending the first request. Neither a grant nor
		// switching to an Alipay method is safe while its result is unknown.
		g.steps <- stripeStep{method: "POST", order: o}
		f.owner.request(t, "POST", start, nil, 502)
		var requestID string
		require.NoError(t, pool.QueryRowContext(t.Context(),
			"SELECT request_id FROM stripe_attempts WHERE order_id=$1 AND session_id IS NULL AND revision=2", o.ID).Scan(&requestID))
		require.NotEmpty(t, requestID)
		// An idempotency key alone cannot be used to query a checkout session.
		adminOrder := func() contract.Order {
			t.Helper()
			list := fetch[[]contract.Order](t, f.admin, "GET", "/api/admin/orders", nil)
			require.Len(t, list, 1)
			return list[0]
		}
		require.Nil(t, adminOrder().PaymentCheck)
		checkoutConflict(t, f, o)
		f.admin.request(t, "POST", grantPath(o.ID), grantInput(grantReason, false), 409)
		f.owner.request(t, "POST", check, nil, 409)
		// Ask for redelivery until the matching session can be looked up.
		notifyStripe(t, f.guest, g.event("completed", g.sessionBody(o, "complete", "unpaid")), 503)

		open := g.sessionBody(o, "open", "unpaid")
		g.steps <- stripeStep{method: "POST", order: o, requestID: requestID, body: open}
		target := fetch[contract.Checkout](t, f.owner, "POST", start, nil)
		require.Equal(t, contract.Stripe, target.Method)
		require.Nil(t, target.QRCode)
		require.True(t, target.URL != nil && *target.URL == "https://checkout.stripe.com/c/pay/"+g.session)
		require.NotNil(t, target.ExpiresAt)
		require.Equal(t, expires.Unix(), target.ExpiresAt.Unix())
		g.steps <- stripeStep{method: "GET", body: open}
		reopened := fetch[contract.Checkout](t, f.owner, "POST", start, nil)
		require.True(t, reopened.URL != nil && *reopened.URL == *target.URL)
		o.StripeAttempt = new(true)
		require.Equal(t, o, fetch[contract.Order](t, f.owner, "GET", path, nil))
		checking := adminOrder().PaymentCheck
		require.NotNil(t, checking)
		require.Equal(t, contract.CheckPending, checking.State)
		require.NotNil(t, checking.NextAt)
		other.request(t, "POST", check, nil, 404)

		pending := g.sessionBody(o, "complete", "unpaid")
		notifyStripe(t, f.guest, g.event("completed", pending), 200)
		g.steps <- stripeStep{method: "GET", body: pending}
		f.owner.request(t, "POST", check, nil, 409)
		f.owner.request(t, "POST", check, nil, 429)
		paid := g.sessionBody(o, "complete", "paid")
		event := g.event("async_payment_succeeded", paid)
		f.admin.request(t, "POST", stripeWebhookPath, nil, 404)
		f.guest.request(t, "POST", stripeWebhookPath, nil, 400)
		bad := *event
		bad.Payload = append(bytes.Clone(event.Payload), '\n')
		notifyStripe(t, f.guest, &bad, 400)
		// Even a valid event must agree with the authenticated session lookup.
		g.steps <- stripeStep{method: "GET", body: strings.Replace(paid, g.intent, "pi_other", 1)}
		notifyStripe(t, f.guest, event, 503)
		require.Empty(t, fetch[[]contract.Subscription](t, f.owner, "GET", "/api/subscriptions", nil))

		f.admin.request(t, "POST", stripeSettingsPath, contract.UpdateStripeSettings{
			Revision: 2, Enabled: false, Reason: "测试停用后在途交易",
		}, 200)
		require.Nil(t, fetch[contract.SiteSettings](t, f.guest, "GET", "/api/site", nil).StripeSandbox)
		f.owner.request(t, "POST", start, nil, 409)
		t.Run("replayed webhook", func(t *testing.T) {
			for range 3 {
				g.steps <- stripeStep{method: "GET", body: paid}
				t.Run("settled", func(t *testing.T) {
					t.Parallel()
					notifyStripe(t, f.guest, event, 200)
				})
			}
		})
		delivered := awaitDelivery(t, f.owner, o)
		require.Equal(t, delivered, fetch[contract.Order](t, f.owner, "POST", check, nil))
		require.Equal(t, delivered.SubscriptionID, onlySubscription(t, f.owner).ID)
		events, _ := orderEvents(t, f, o.ID, "", g.key, g.secret, g.intent, g.session, requestID, event.Header)
		require.Equal(t, []string{"delivery.delivered", "payment.applied", "payment.stripe_checkout", "order.created"}, events)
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

func TestStripeQueryAndChannelBinding(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f, g := stripeShop(t, pool)
		enableAlipay(t, f, 1)
		alipay := f.purchase(t)
		checkout(t, f, alipay, "desktop")
		f.owner.request(t, "POST", "/api/orders/"+alipay.ID+"/checkout?method=stripe", nil, 409)
		expiring := f.purchase(t)
		_, err := pool.ExecContext(t.Context(), "UPDATE orders SET pay_before=$1 WHERE id=$2", time.Now().UTC().Add(30*time.Minute), expiring.ID)
		require.NoError(t, err)
		f.owner.request(t, "POST", "/api/orders/"+expiring.ID+"/checkout?method=stripe", nil, 409)

		o := f.purchase(t)
		path := "/api/orders/" + o.ID
		g.steps <- stripeStep{method: "POST", order: o, body: g.sessionBody(o, "open", "unpaid")}
		f.owner.request(t, "POST", path+"/checkout?method=stripe", nil, 200)
		paid := g.sessionBody(o, "complete", "paid")
		g.steps <- stripeStep{method: "GET", body: strings.Replace(paid, o.ID, "unrelated", 1)}
		f.owner.request(t, "POST", path+"/check-payment", nil, 502)
		_, err = pool.ExecContext(t.Context(), "UPDATE stripe_attempts SET last_query_at=0 WHERE order_id=$1", o.ID)
		require.NoError(t, err)
		g.steps <- stripeStep{method: "GET", body: paid}
		got := fetch[contract.Order](t, f.owner, "POST", path+"/check-payment", nil)
		require.Equal(t, new(true), got.StripeAttempt)
		require.Nil(t, got.AlipayAttempt)
		awaitDelivery(t, f.owner, o)
		g.steps <- stripeStep{method: "GET", body: paid}
		notifyStripe(t, f.guest, g.event("completed", paid), 200)
		var count, attempts int
		require.NoError(t, pool.QueryRowContext(t.Context(), `SELECT COUNT(*), (SELECT COUNT(*) FROM stripe_attempts)
			FROM payment_events WHERE order_id=$1 AND transaction_id=$2`, o.ID, "stripe-test:"+g.intent).Scan(&count, &attempts))
		require.Equal(t, 1, count)
		require.Equal(t, 1, attempts)
		require.NotEmpty(t, onlySubscription(t, f.owner).ID)
	})
}

func TestStripeLatePaymentReview(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f, g := stripeShop(t, pool)
		o := f.purchase(t)
		path := "/api/orders/" + o.ID
		g.steps <- stripeStep{method: "POST", order: o, body: g.sessionBody(o, "open", "unpaid")}
		f.owner.request(t, "POST", path+"/checkout?method=stripe", nil, 200)
		f.owner.request(t, "POST", path+"/cancel", nil, 200)
		paid := g.sessionBody(o, "complete", "paid")
		event := g.event("completed", paid)
		for range 2 {
			g.steps <- stripeStep{method: "GET", body: paid}
			notifyStripe(t, f.guest, event, 200)
		}
		got := fetch[contract.Order](t, f.owner, "GET", path, nil)
		require.Equal(t, "review", got.Status)
		require.Equal(t, 1, got.ReviewPending)
		require.Empty(t, got.SubscriptionID)
		page := fetch[contract.PaymentReviewPage](t, f.admin, "GET", reviewsPath+"?orderId="+o.ID, nil)
		require.Len(t, page.Items, 1)
		require.Equal(t, "cancelled", page.Items[0].Code)
		require.Equal(t, new(true), page.Items[0].StripeSandbox)
		require.Nil(t, page.Items[0].AlipaySandbox)
		require.Empty(t, fetch[[]contract.Subscription](t, f.owner, "GET", "/api/subscriptions", nil))
	})
}
