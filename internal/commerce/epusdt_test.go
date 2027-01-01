// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/zhenmakes/paykoi"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/payments"
	"subkite.local/subscriptions/internal/store"
	"subkite.local/subscriptions/internal/testdb"
)

func TestEpusdtSettlement(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		testEpusdtCheckout(t, pool, false)
	})
}

func TestEpusdtCancellationDuringCheckout(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		testEpusdtCheckout(t, pool, true)
	})
}

func testEpusdtCheckout(t *testing.T, pool *db.DB, cancel bool) {
	s, admin, o := reviewFixture(t, pool)
	exerciseEpusdt(t, s, admin, o, cancel)
}

func TestAutomaticEpusdt(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		c := autoFixture(t, pool)
		o := c.autoPurchase(t, "purchase", "")
		exerciseEpusdt(t, c.Service, c.admin, o, false)
		require.NoError(t, c.deliver(t.Context(), Deliver{Order: o.ID, Version: 1}))
		count(t, c.Service, "xui_clients", 1)
		require.True(t, c.remote.current.Enabled)
	})
}

func exerciseEpusdt(t *testing.T, s *Service, admin string, o store.Order, cancel bool) {
	t.Helper()
	ctx, pool := t.Context(), s.pool
	s.SetPaymentOrigin(checkoutOrigin)
	const origin = "https://gateway.example.test"
	const trade = "20260523171652123456001"
	key := rand.Text()
	save := func(rev int, enabled bool, secret string) {
		t.Helper()
		require.NoError(t, pool.InTx(ctx, func(tx *sql.Tx) error {
			_, err := payments.SaveEpusdt(ctx, tx, s.key, contract.UpdateEpusdtSettings{
				Revision: rev, Enabled: enabled, ConfirmLive: new(enabled), GatewayURL: origin, PID: "1000", SecretKey: &secret, Reason: "测试网关设置变更",
			})
			return err
		}))
	}
	save(1, true, key)
	price := strings.TrimRight(strings.TrimRight(fmt.Sprintf("%d.%02d", o.AmountMinor/100, o.AmountMinor%100), "0"), ".")
	cashier := origin + "/pay/checkout-counter/" + trade
	expiry := time.Now().Add(5 * time.Minute).Unix()
	var merchant string
	var creates int
	s.epusdtTransport = checkoutTransport(func(r *http.Request) (*http.Response, error) {
		reply := func(body string) *http.Response {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{"Content-Type": {"application/json"}}}
		}
		if r.Method == http.MethodGet {
			require.Equal(t, origin+"/pay/check-status/"+trade, r.URL.String())
			return reply(fmt.Sprintf(`{"status_code":200,"data":{"trade_id":%q,"status":2}}`, trade)), nil
		}
		defer r.Body.Close()
		require.Equal(t, origin+"/payments/gmpay/v1/order/create-transaction", r.URL.String())
		var req map[string]any
		dec := json.NewDecoder(r.Body)
		dec.UseNumber()
		require.NoError(t, dec.Decode(&req))
		require.Equal(t, json.Number(price), req["amount"])
		require.Equal(t, checkoutOrigin+EpusdtNotifyPath, req["notify_url"])
		require.Equal(t, checkoutOrigin+"/orders?epusdt=return&order="+o.ID, req["redirect_url"])
		require.Equal(t, strings.ReplaceAll(o.ID, "-", ""), req["order_id"])
		creates++
		if creates == 1 {
			merchant = req["order_id"].(string)
			return nil, io.ErrUnexpectedEOF
		}
		require.Equal(t, merchant, req["order_id"])
		if cancel {
			_, err := s.Cancel(ctx, o.ID, o.OwnerID)
			require.NoError(t, err)
		}
		return reply(fmt.Sprintf(`{"status_code":200,"data":{"trade_id":%q,"order_id":%q,"amount":%s,"currency":"CNY","actual_amount":2.640,
 "receive_address":"TExampleMerchant","token":"USDT","status":1,"expiration_time":%d,"payment_url":%q}}`, trade, merchant, price, expiry, cashier)), nil
	})
	checkout := func() (CheckoutResult, error) { return s.CheckoutInEnvironment(ctx, o.ID, o.OwnerID, "epusdt", true) }
	_, err := s.CheckoutWithMethod(ctx, o.ID, o.OwnerID, "epusdt")
	require.ErrorIs(t, err, payments.ErrConflict)
	count(t, s, "epusdt_attempts", 0)
	_, err = checkout()
	require.ErrorIs(t, err, ErrCheckoutUnavailable)
	_, err = s.CheckPayment(ctx, o.ID, o.OwnerID)
	require.ErrorIs(t, err, ErrEpusdtReview)
	for _, channel := range []string{"stripe", "desktop"} {
		_, err = s.CheckoutInEnvironment(ctx, o.ID, o.OwnerID, channel, true)
		require.ErrorIs(t, err, ErrChannelBound)
	}
	_, err = s.Grant(ctx, admin, o.ID, "测试赠送", o.AutoDelivery)
	require.ErrorIs(t, err, ErrConflict)
	notify := func(amount, actual, address, secret string) (paykoi.Acknowledgement, error) {
		hash := strings.Repeat("a", 64)
		mac := hmac.New(sha256.New, []byte(secret))
		fmt.Fprintf(mac, "actual_amount=%s&amount=%s&block_transaction_id=%s&order_id=%s&pid=1000&receive_address=%s&status=2&token=USDT&trade_id=%s", actual, amount, hash, merchant, address, trade)
		body := fmt.Sprintf(`{"pid":"1000","order_id":%q,"trade_id":%q,"amount":%s,"actual_amount":%s,"receive_address":%q,"token":"USDT",
 "status":2,"block_transaction_id":%q,"signature":%q}`, merchant, trade, amount, actual, address, hash, hex.EncodeToString(mac.Sum(nil)))
		return s.ReceiveEpusdt(ctx, paykoi.WebhookInput{Method: "POST", Header: http.Header{"Content-Type": {"application/json"}}, Body: []byte(body)})
	}
	valid := func() (paykoi.Acknowledgement, error) { return notify(price, "2.64", "TExampleMerchant", key) }
	_, err = valid()
	require.ErrorIs(t, err, ErrPaymentQuery)
	ticket, err := checkout()
	// A public EPUSDT lookup cannot authorize settlement. There must be no
	// background task even when a complete quote was saved.
	count(t, s, "payment_checks", 0)
	if cancel {
		require.ErrorIs(t, err, ErrConflict)
		require.Empty(t, ticket.URL)
	} else {
		require.NoError(t, err)
		require.Equal(t, cashier, ticket.URL)
		require.Equal(t, expiry, ticket.ExpiresAt.Unix())
		again, err := checkout()
		require.NoError(t, err)
		require.Equal(t, ticket, again)
		require.Equal(t, 2, creates)
		_, err = s.CheckPayment(ctx, o.ID, o.OwnerID)
		require.ErrorIs(t, err, ErrEpusdtConfirming)
		_, err = s.CheckPayment(ctx, o.ID, o.OwnerID)
		require.ErrorIs(t, err, ErrCheckLater)
	}
	save(2, false, rand.Text())
	_, err = notify(price, "2.64", "TExampleMerchant", rand.Text())
	require.ErrorIs(t, err, ErrSignature)
	for _, mismatch := range [][3]string{{"0.02", "2.64", "TExampleMerchant"}, {price, "2.65", "TExampleMerchant"}, {price, "2.64", "TAnotherRecipient"}} {
		_, err = notify(mismatch[0], mismatch[1], mismatch[2], key)
		require.ErrorIs(t, err, ErrInvalid)
	}
	count(t, s, "payment_events", 0)
	// Duplicate notifications may arrive before the first acknowledgement.
	var wg sync.WaitGroup
	var acks [2]paykoi.Acknowledgement
	var errs [2]error
	for i := range acks {
		wg.Go(func() { acks[i], errs[i] = valid() })
	}
	wg.Wait()
	for i, ack := range acks {
		require.NoError(t, errs[i])
		require.Equal(t, http.StatusOK, ack.StatusCode)
		require.Equal(t, "ok", string(ack.Body))
	}
	count(t, s, "payment_events", 1)
	if cancel {
		count(t, s, "subscriptions", 0)
		checkReviewOrder(t, pool, o.ID, "review", 1, 0)
	} else {
		count(t, s, "subscriptions", 1)
		paid, err := s.CheckPayment(ctx, o.ID, o.OwnerID)
		require.NoError(t, err)
		require.True(t, paid.PaidAt.Valid)
	}
}

func TestEpusdtQuoteDeadline(t *testing.T) {
	now := time.Now()
	a := epusdtAttempt{expiry: now.Add(time.Minute).Unix()}
	ticket, err := a.checkout(checkoutOrigin, now.Add(10*time.Second))
	require.NoError(t, err)
	require.Equal(t, now.Add(10*time.Second), *ticket.ExpiresAt)
	a.expiry = now.Add(-time.Minute).Unix()
	_, err = a.checkout(checkoutOrigin, now.Add(time.Hour))
	require.ErrorIs(t, err, ErrEpusdtExpired)
}
