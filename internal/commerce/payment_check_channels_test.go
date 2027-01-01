// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/payments"
	"subkite.local/subscriptions/internal/testdb"
)

// Only move the persisted schedule forward. Keep the real query, verification,
// ledger, review and job paths. Transports are local to each serial test.
func runChannelCheck(t *testing.T, s *Service, id, want string, attempt int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	execFixture(t, s.pool, "UPDATE payment_checks SET next_at=1 WHERE order_id=$1", id)
	processed, err := s.checkOnePayment(ctx)
	require.NoError(t, err)
	require.True(t, processed)
	var state string
	var attempts int
	var last, next int64
	require.NoError(t, s.pool.QueryRowContext(ctx,
		"SELECT state,attempts,last_at,next_at FROM payment_checks WHERE order_id=$1", id).
		Scan(&state, &attempts, &last, &next))
	require.Equal(t, want, state)
	require.Equal(t, attempt, attempts)
	require.Positive(t, last)
	if want == "settled" {
		require.Zero(t, next)
	} else {
		require.Greater(t, next, last)
	}
	processed, err = s.checkOnePayment(ctx)
	require.NoError(t, err)
	require.False(t, processed)
}

func alipayProbeReply(p *checkoutSandbox, number, amount, status string, valid bool) *http.Response {
	body := fmt.Sprintf(`{"code":"10000","out_trade_no":%q,"trade_no":"T123","trade_status":%q,"total_amount":%q}`,
		number, status, amount)
	signature := p.sign(body)
	if !valid {
		signature = p.sign("{}")
	}
	raw := `{"alipay_trade_query_response":` + body + `,"sign":"` + signature + `"}`
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(raw))}
}

func TestPaymentCheckAlipayRetryAndHistoricMerchant(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, order, gateway := checkoutFixture(t, pool)
		_, err := s.Checkout(ctx, order.ID, order.OwnerID)
		require.NoError(t, err)
		a, err := findAttempt(ctx, pool, order.ID)
		require.NoError(t, err)
		require.NoError(t, pool.InTx(ctx, func(tx *sql.Tx) error {
			_, err := payments.Save(ctx, tx, s.key, contract.UpdateAlipaySettings{
				Revision: 2, Enabled: false, AppID: "123", SellerID: "456", Reason: "暂停发起新支付",
			})
			return err
		}))
		amount := fmt.Sprintf("%d.%02d", order.AmountMinor/100, order.AmountMinor%100)
		calls := 0
		gateway.handle = func(method string, biz map[string]string) (*http.Response, error) {
			require.Equal(t, "alipay.trade.query", method)
			require.Equal(t, a.number, biz["out_trade_no"])
			calls++
			switch calls {
			case 1:
				return nil, context.DeadlineExceeded
			case 2:
				return alipayProbeReply(gateway, a.number, amount, "TRADE_SUCCESS", false), nil
			case 3:
				return alipayProbeReply(gateway, a.number, amount, "WAIT_BUYER_PAY", true), nil
			default:
				return alipayProbeReply(gateway, a.number, amount, "TRADE_SUCCESS", true), nil
			}
		}
		for i, state := range []string{"retrying", "retrying", "unconfirmed", "settled"} {
			// Simulate the shared manual/worker query cooldown elapsing.
			execFixture(t, pool, "UPDATE alipay_attempts SET last_query_at=0 WHERE order_id=$1", order.ID)
			runChannelCheck(t, s, order.ID, state, i+1)
			require.Equal(t, i+1, calls)
			if state != "settled" {
				checkReviewOrder(t, pool, order.ID, "pending", 0, 0)
				count(t, s, "payment_events", 0)
				count(t, s, "entitlements", 0)
				count(t, s, "delivery_tasks", 0)
			}
		}
		checkReviewOrder(t, pool, order.ID, "processing", 0, 0)
		count(t, s, "payment_events", 1)
		count(t, s, "entitlements", 1)
		count(t, s, "delivery_tasks", 1)
	})
}

func TestPaymentCheckAlipayCallbackWhileQueryInFlight(t *testing.T) {
	for _, status := range []string{"TRADE_SUCCESS", "WAIT_BUYER_PAY"} {
		t.Run(status, func(t *testing.T) {
			testdb.Each(t, func(t *testing.T, pool *db.DB) {
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				s, order, gateway := checkoutFixture(t, pool)
				_, err := s.Checkout(ctx, order.ID, order.OwnerID)
				require.NoError(t, err)
				amount := fmt.Sprintf("%d.%02d", order.AmountMinor/100, order.AmountMinor%100)
				calls := 0
				gateway.handle = func(method string, biz map[string]string) (*http.Response, error) {
					require.Equal(t, "alipay.trade.query", method)
					calls++
					// A signed callback commits before the in-flight query response.
					// This also verifies that the worker holds no SQLite writer lock.
					form := url.Values{
						"app_id": {"123"}, "seller_id": {"456"}, "out_trade_no": {biz["out_trade_no"]},
						"trade_no": {"T123"}, "trade_status": {"TRADE_SUCCESS"}, "total_amount": {amount},
					}
					form.Set("sign", gateway.sign(form.Encode()))
					form.Set("sign_type", "RSA2")
					require.NoError(t, s.ReceiveAlipay(ctx, form))
					// The provider may reply with a stale pending snapshot. Neither
					// that snapshot nor the same paid result should reopen the job.
					return alipayProbeReply(gateway, biz["out_trade_no"], amount, status, true), nil
				}
				runChannelCheck(t, s, order.ID, "settled", 1)
				require.Equal(t, 1, calls)
				checkReviewOrder(t, pool, order.ID, "processing", 0, 0)
				count(t, s, "payment_events", 1)
				count(t, s, "payment_reviews", 0)
				count(t, s, "entitlements", 1)
				count(t, s, "delivery_tasks", 1)
				count(t, s, "notifications", 1)
			})
		})
	}
}

func TestPaymentCheckStripeMissingSessionDoesNotCreatePayment(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, owner, _ := setupStripeWindow(t, pool)
		order, err := s.Create(ctx, Purchase{Owner: owner, Kind: "purchase", Plan: "duo", Request: rand.Text()})
		require.NoError(t, err)
		original := http.DefaultTransport
		t.Cleanup(func() { http.DefaultTransport = original })
		calls := 0
		http.DefaultTransport = checkoutTransport(func(r *http.Request) (*http.Response, error) {
			if r.Body != nil {
				defer r.Body.Close()
			}
			calls++
			require.Equal(t, http.MethodPost, r.Method)
			return nil, context.DeadlineExceeded
		})
		_, err = s.CheckoutWithMethod(ctx, order.ID, owner, "stripe")
		require.ErrorIs(t, err, ErrCheckoutUnavailable)
		a, err := readStripeAttempt(ctx, pool, order.ID)
		require.NoError(t, err)
		require.NotEmpty(t, a.request)
		require.Empty(t, a.session)
		count(t, s, "payment_checks", 0)
		// Even a stale schedule must not turn a missing session into a new checkout.
		execFixture(t, pool, "INSERT INTO payment_checks(order_id,next_at) VALUES ($1,1)", order.ID)
		processed, err := s.checkOnePayment(ctx)
		require.NoError(t, err)
		require.False(t, processed)
		require.Equal(t, 1, calls)
		checkReviewOrder(t, pool, order.ID, "pending", 0, 0)
		count(t, s, "payment_events", 0)
		count(t, s, "entitlements", 0)
	})
}

func TestPaymentCheckStripeOriginalSession(t *testing.T) {
	for _, scenario := range []string{"paid", "cancelled", "amount"} {
		t.Run(scenario, func(t *testing.T) {
			testdb.Each(t, func(t *testing.T, pool *db.DB) {
				ctx := t.Context()
				s, owner, _ := setupStripeWindow(t, pool)
				order, err := s.Create(ctx, Purchase{Owner: owner, Kind: "purchase", Plan: "duo", Request: rand.Text()})
				require.NoError(t, err)
				session, intent := "cs_test_"+rand.Text(), "pi_"+rand.Text()
				original := http.DefaultTransport
				t.Cleanup(func() { http.DefaultTransport = original })
				var auth string
				calls := 0
				http.DefaultTransport = checkoutTransport(func(r *http.Request) (*http.Response, error) {
					if r.Body != nil {
						defer r.Body.Close()
					}
					calls++
					const endpoint = "https://api.stripe.com/v1/checkout/sessions"
					status, paid, pi := "open", "unpaid", "null"
					amount := order.AmountMinor
					if calls == 1 {
						require.Equal(t, http.MethodPost, r.Method)
						require.Equal(t, endpoint, r.URL.String())
						auth = r.Header.Get("Authorization")
						require.NotEmpty(t, auth)
					} else {
						require.Equal(t, http.MethodGet, r.Method)
						require.Equal(t, endpoint+"/"+session, r.URL.String())
						require.True(t, auth == r.Header.Get("Authorization"), "must use original merchant")
						status, paid, pi = "complete", "paid", fmt.Sprintf("%q", intent)
						if scenario == "amount" {
							amount++
						}
					}
					body := fmt.Sprintf(`{"object":"checkout.session","id":%q,"livemode":false,"mode":"payment",
						"client_reference_id":%q,"currency":"cny","amount_total":%d,"expires_at":%d,
						"url":"https://checkout.stripe.com/c/pay/%s","status":%q,"payment_status":%q,"payment_intent":%s}`,
						session, order.ID, amount, order.PayBefore.Time.Unix(), session, status, paid, pi)
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)),
						Header: http.Header{"Content-Type": {"application/json"}}}, nil
				})
				_, err = s.CheckoutWithMethod(ctx, order.ID, owner, "stripe")
				require.NoError(t, err)
				require.NoError(t, pool.InTx(ctx, func(tx *sql.Tx) error {
					_, err := payments.SaveStripe(ctx, tx, s.key, contract.UpdateStripeSettings{
						Enabled: true, Revision: 2, APIKey: new("rk_test_" + rand.Text()), Reason: "更换测试凭据",
					})
					return err
				}))
				if scenario == "cancelled" {
					_, err = s.Cancel(ctx, order.ID, owner)
					require.NoError(t, err)
				}
				runChannelCheck(t, s, order.ID, "settled", 1)
				require.Equal(t, 2, calls)
				count(t, s, "payment_events", 1)
				if scenario != "paid" {
					checkReviewOrder(t, pool, order.ID, "review", 1, 0)
					checkReview(t, pool, DemoReceipt{Order: order.ID, Transaction: "stripe-test:" + intent}, scenario, "open", 1)
					count(t, s, "entitlements", 0)
					count(t, s, "delivery_tasks", 0)
				} else {
					checkReviewOrder(t, pool, order.ID, "processing", 0, 0)
					count(t, s, "entitlements", 1)
					count(t, s, "delivery_tasks", 1)
				}
			})
		})
	}
}
