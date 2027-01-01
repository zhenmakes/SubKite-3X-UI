// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/zhenmakes/paykoi/alipay"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/payments"
	"subkite.local/subscriptions/internal/store"
	"subkite.local/subscriptions/internal/testdb"
)

type refundSandbox struct {
	*checkoutSandbox
	number, amount, request string
	submits, lookups        int
	timeout, live           bool
	fault                   string
}

// Use an original signed sale and synthetic provider key. The transport has
// no network fallback, including in the presence of configuration changes.
func paidAlipayFixture(t *testing.T, pool *db.DB) (*Service, string, store.Order, *refundSandbox) {
	t.Helper()
	return signedSaleFixture(t, pool, false)
}

func signedSaleFixture(t *testing.T, pool *db.DB, live bool) (*Service, string, store.Order, *refundSandbox) {
	t.Helper()
	ctx := t.Context()
	s, o, g := checkoutFixture(t, pool)
	if live {
		app, err := rsa.GenerateKey(rand.Reader, 2048)
		require.NoError(t, err)
		require.NoError(t, pool.InTx(ctx, func(tx *sql.Tx) error {
			_, err := payments.Save(ctx, tx, s.key, contract.UpdateAlipaySettings{
				Revision: 2, Enabled: true, AppID: "123", SellerID: "456", Reason: "离线测试正式环境",
				Sandbox: new(false), ConfirmLive: new(true),
				PrivateKey:      new(base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PrivateKey(app))),
				AlipayPublicKey: new(base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PublicKey(&g.key.PublicKey))),
			})
			return err
		}))
	}
	var admin string
	require.NoError(t, pool.QueryRowContext(ctx, "SELECT id FROM users WHERE role='admin'").Scan(&admin))
	_, err := s.CheckoutInEnvironment(ctx, o.ID, o.OwnerID, "desktop", live)
	require.NoError(t, err)
	a, err := findAttempt(ctx, pool, o.ID)
	require.NoError(t, err)
	amount := fmt.Sprintf("%d.%02d", o.AmountMinor/100, o.AmountMinor%100)
	form := url.Values{
		"app_id": {"123"}, "seller_id": {"456"}, "out_trade_no": {a.number},
		"trade_no": {"T123"}, "trade_status": {"TRADE_SUCCESS"}, "total_amount": {amount},
	}
	form.Set("sign", g.sign(form.Encode()))
	form.Set("sign_type", "RSA2")
	require.NoError(t, s.ReceiveAlipay(ctx, form))
	paid, err := store.New(pool).FindOrder(ctx, o.ID)
	require.NoError(t, err)
	require.True(t, paid.PaidAt.Valid && paid.SubscriptionID.Valid)
	gateway := &refundSandbox{checkoutSandbox: g, number: a.number, amount: amount, live: live}
	http.DefaultTransport = gateway
	return s, admin, paid, gateway
}

func (g *refundSandbox) RoundTrip(r *http.Request) (*http.Response, error) {
	defer r.Body.Close()
	t := g.t
	gateway := alipay.SandboxGateway
	if g.live {
		gateway = alipay.ProductionGateway
	}
	require.Equal(t, gateway, r.URL.String())
	require.Equal(t, http.MethodPost, r.Method)
	require.NoError(t, r.ParseForm())
	require.Equal(t, "123", r.PostForm.Get("app_id"))
	require.NotEmpty(t, r.PostForm.Get("sign"))
	method := r.PostForm.Get("method")
	var biz map[string]string
	require.NoError(t, json.Unmarshal([]byte(r.PostForm.Get("biz_content")), &biz))
	require.NotContains(t, biz, "refund_reason")
	require.Equal(t, "T123", biz["trade_no"])
	body := map[string]string{"code": "10000", "trade_no": "T123", "out_trade_no": g.number}
	if method != "alipay.trade.query" {
		require.NotEmpty(t, biz["out_request_no"])
		if g.request == "" {
			g.request = biz["out_request_no"]
		}
		require.Equal(t, g.request, biz["out_request_no"])
		body["out_request_no"] = g.request
	}
	switch method {
	case "alipay.trade.query":
		require.Equal(t, g.number, biz["out_trade_no"])
		if g.fault == "preflight_timeout" {
			return nil, context.DeadlineExceeded
		}
		body["trade_status"], body["total_amount"] = "TRADE_SUCCESS", g.amount
		if g.fault == "original" {
			body["total_amount"] = "0.01"
		}
	case "alipay.trade.refund":
		require.Equal(t, g.amount, biz["refund_amount"])
		g.submits++
		if g.timeout {
			return nil, context.DeadlineExceeded
		}
		body["fund_change"], body["refund_fee"] = "Y", g.amount
	case "alipay.trade.fastpay.refund.query":
		g.lookups++
		require.Equal(t, g.number, biz["out_trade_no"])
		body["refund_status"], body["refund_amount"] = "REFUND_SUCCESS", g.amount
		switch g.fault {
		case "missing":
			body = map[string]string{"code": "10000"}
		case "unknown":
			body["refund_status"] = "UNKNOWN"
		case "amount":
			body["refund_amount"] = "0.01"
		case "no_amount":
			delete(body, "refund_amount")
		case "request":
			body["out_request_no"] = "OTHER"
		case "trade":
			body["trade_no"] = "T456"
		case "order":
			body["out_trade_no"] = "different"
		case "currency":
			body["refund_currency"] = "USD"
		}
	default:
		t.Fatal("unexpected gateway request")
	}
	data, err := json.Marshal(body)
	require.NoError(t, err)
	signature := g.sign(string(data))
	if g.fault == "signature" && method == "alipay.trade.fastpay.refund.query" {
		signature = g.sign("{}")
	}
	raw := fmt.Sprintf(`{"%s_response":%s,"sign":%q}`, strings.ReplaceAll(method, ".", "_"), data, signature)
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(raw))}, nil
}

func TestRefundAlipayVerifiesOriginalAndSingleRefund(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, _, o, g := paidAlipayFixture(t, pool)
		ctx := t.Context()
		trade := refundTrade{order: o.ID, request: rand.Text(), amount: o.AmountMinor}
		require.NoError(t, pool.InTx(ctx, func(tx *sql.Tx) error {
			_, err := payments.Save(ctx, tx, s.key, contract.UpdateAlipaySettings{Revision: 2, Enabled: false, AppID: "123", SellerID: "456", Reason: "停用新订单支付"})
			return err
		}))
		// Before submitting, verify the amount on the original remote trade
		// even when both local records match.
		g.fault = "original"
		state, err := s.refundAlipay(ctx, trade, true)
		require.ErrorIs(t, err, ErrPaymentQuery)
		require.ErrorIs(t, err, errRefundNotSubmitted)
		require.Equal(t, "verifying", state)
		require.Zero(t, g.submits)
		// A cumulative refund reply alone cannot authorize revocation.
		g.fault = "missing"
		state, err = s.refundAlipay(ctx, trade, true)
		require.NoError(t, err)
		require.Equal(t, "verifying", state)
		require.Equal(t, 1, g.submits)
		require.Equal(t, 1, g.lookups)
		require.Equal(t, trade.request, g.request)
		for _, fault := range []string{"unknown", "signature", "amount", "no_amount", "request", "trade", "order", "currency"} {
			g.fault = fault
			state, err = s.refundAlipay(ctx, trade, false)
			require.NotErrorIs(t, err, errRefundNotSubmitted, fault)
			require.Equal(t, "verifying", state, fault)
		}
		g.fault = ""
		state, err = s.refundAlipay(ctx, trade, false)
		require.NoError(t, err)
		require.Equal(t, "refunded", state)
		require.Equal(t, 1, g.submits)
	})
}

func TestRefundAlipayLiveRequiresApproval(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, _, o, g := signedSaleFixture(t, pool, true)
		trade := refundTrade{order: o.ID, request: rand.Text(), amount: o.AmountMinor}
		state, err := s.refundAlipay(t.Context(), trade, true)
		require.Error(t, err)
		require.Equal(t, "verifying", state)
		require.Zero(t, g.submits)
		trade.live = true
		state, err = s.refundAlipay(t.Context(), trade, true)
		require.NoError(t, err)
		require.Equal(t, "refunded", state)
		require.Equal(t, 1, g.submits)
		require.Equal(t, 1, g.lookups)
	})
}

func TestRefundAlipayTimeoutOnlyLooksUpOriginalRequest(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, _, o, g := paidAlipayFixture(t, pool)
		trade := refundTrade{order: o.ID, request: rand.Text(), amount: o.AmountMinor}
		g.fault = "preflight_timeout"
		state, err := s.refundAlipay(t.Context(), trade, true)
		require.ErrorIs(t, err, errRefundNotSubmitted)
		require.ErrorIs(t, err, ErrPaymentQuery)
		require.Equal(t, "verifying", state)
		require.Zero(t, g.submits)
		require.Zero(t, g.lookups)
		g.fault = ""
		g.timeout = true
		state, err = s.refundAlipay(t.Context(), trade, true)
		require.ErrorIs(t, err, ErrPaymentQuery)
		require.NotErrorIs(t, err, errRefundNotSubmitted)
		require.Equal(t, "verifying", state)
		require.Equal(t, 1, g.submits)
		require.Zero(t, g.lookups)
		state, err = s.refundAlipay(t.Context(), trade, false)
		require.NoError(t, err)
		require.Equal(t, "refunded", state)
		require.Equal(t, 1, g.submits)
		require.Equal(t, 1, g.lookups)
	})
}

func TestRefundAlipayRejectsChangedBinding(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, _, o, g := paidAlipayFixture(t, pool)
		trade := refundTrade{order: o.ID, request: rand.Text(), amount: o.AmountMinor}
		check := func(cause error) {
			t.Helper()
			state, err := s.refundAlipay(t.Context(), trade, true)
			require.ErrorIs(t, err, errRefundNotSubmitted)
			require.ErrorIs(t, err, cause)
			require.Equal(t, "verifying", state)
			state, err = s.refundAlipay(t.Context(), trade, false)
			require.NotErrorIs(t, err, errRefundNotSubmitted)
			require.ErrorIs(t, err, cause)
			require.Equal(t, "verifying", state)
			require.Zero(t, g.submits)
			require.Zero(t, g.lookups)
		}
		request := trade.request
		trade.request = ""
		check(ErrInvalid)
		trade.request = request
		trade.live = true
		check(sql.ErrNoRows)
		trade.live = false
		trade.amount++
		check(sql.ErrNoRows)
		trade.amount = o.AmountMinor
		execFixture(t, pool, "UPDATE payment_events SET amount_minor=amount_minor+1 WHERE order_id=$1", o.ID)
		check(sql.ErrNoRows)
		execFixture(t, pool, "UPDATE payment_events SET amount_minor=$2,transaction_id='alipay-live:T123' WHERE order_id=$1", o.ID, o.AmountMinor)
		check(ErrConflict)
	})
}

func TestRefundAlipayInvalidProofAfterSubmitIsAmbiguous(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, _, o, g := paidAlipayFixture(t, pool)
		trade := refundTrade{order: o.ID, request: rand.Text(), amount: o.AmountMinor}
		g.fault = "signature"
		state, err := s.refundAlipay(t.Context(), trade, true)
		require.ErrorIs(t, err, ErrPaymentQuery)
		require.NotErrorIs(t, err, errRefundNotSubmitted)
		require.Equal(t, "verifying", state)
		require.Equal(t, 1, g.submits)
		require.Equal(t, 1, g.lookups)
	})
}
