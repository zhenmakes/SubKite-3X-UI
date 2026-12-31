// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/payments"
	"subkite.local/subscriptions/internal/store"
	"subkite.local/subscriptions/internal/testdb"
)

const (
	checkoutOrigin = "https://shop.example.test"
	checkoutCode   = "https://qr.example.test/scan?q=a%2Bb&token=opaque"
)

// PayKoi uses http.DefaultTransport. These non-parallel tests replace it
// before any checkout and never delegate a request to the network.
type checkoutSandbox struct {
	t      *testing.T
	key    *rsa.PrivateKey
	handle func(method string, biz map[string]string) (*http.Response, error)
}

func checkoutFixture(t *testing.T, pool *db.DB) (*Service, store.Order, *checkoutSandbox) {
	t.Helper()
	s, _, o := reviewFixture(t, pool)
	s.SetPaymentOrigin(checkoutOrigin)
	app, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	provider, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	require.NoError(t, pool.InTx(t.Context(), func(tx *sql.Tx) error {
		_, err := payments.Save(t.Context(), tx, s.key, contract.UpdateAlipaySettings{
			Revision: 1, Enabled: true, AppID: "123", SellerID: "456", Reason: "开启测试沙箱",
			PrivateKey:      new(base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PrivateKey(app))),
			AlipayPublicKey: new(base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PublicKey(&provider.PublicKey))),
		})
		return err
	}))
	transport := &checkoutSandbox{t: t, key: provider}
	old := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = old })
	return s, o, transport
}

func (p *checkoutSandbox) RoundTrip(r *http.Request) (*http.Response, error) {
	defer r.Body.Close()
	t := p.t
	require.Equal(t, http.MethodPost, r.Method)
	require.Equal(t, "https://openapi-sandbox.dl.alipaydev.com/gateway.do", r.URL.String())
	require.NoError(t, r.ParseForm())
	require.Equal(t, "123", r.PostForm.Get("app_id"))
	require.NotEmpty(t, r.PostForm.Get("sign"))
	require.False(t, r.PostForm.Has("return_url"))
	var biz map[string]string
	require.NoError(t, json.Unmarshal([]byte(r.PostForm.Get("biz_content")), &biz))
	require.Len(t, biz["out_trade_no"], 32)
	method := r.PostForm.Get("method")
	if method == "alipay.trade.precreate" {
		require.Equal(t, checkoutOrigin+AlipayNotifyPath, r.PostForm.Get("notify_url"))
		require.Equal(t, "FACE_TO_FACE_PAYMENT", biz["product_code"])
	} else {
		require.Equal(t, "alipay.trade.query", method)
	}
	require.NotNil(t, p.handle, "unexpected sandbox request")
	return p.handle(method, biz)
}

func (p *checkoutSandbox) sign(data string) string {
	hash := sha256.Sum256([]byte(data))
	sig, err := rsa.SignPKCS1v15(rand.Reader, p.key, crypto.SHA256, hash[:])
	require.NoError(p.t, err)
	return base64.StdEncoding.EncodeToString(sig)
}

func (p *checkoutSandbox) reply(body string) *http.Response {
	raw := `{"alipay_trade_precreate_response":` + body + `,"sign":"` + p.sign(body) + `"}`
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(raw))}
}

func (p *checkoutSandbox) qr(id string) *http.Response {
	return p.reply(fmt.Sprintf(`{"code":"10000","out_trade_no":%q,"qr_code":%q}`, id, checkoutCode))
}

func TestAlipayCheckoutMethods(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		s, o, p := checkoutFixture(t, pool)
		for _, method := range []string{"", "QR", " qr", "app"} {
			_, err := s.CheckoutWithMethod(ctx, o.ID, o.OwnerID, method)
			require.ErrorIs(t, err, ErrInvalid)
		}
		_, err := s.CheckoutWithMethod(ctx, o.ID, "other", "qr")
		require.ErrorIs(t, err, sql.ErrNoRows)
		count(t, s, "alipay_attempts", 0)

		// While the first QR is in flight, retry using every method. All
		// must see the committed binding, even on single-connection SQLite.
		calls := 0
		p.handle = func(method string, biz map[string]string) (*http.Response, error) {
			calls++
			require.Equal(t, "alipay.trade.precreate", method)
			a, err := findAttempt(ctx, pool, o.ID)
			require.NoError(t, err)
			require.Equal(t, 2, a.revision)
			require.Equal(t, a.number, biz["out_trade_no"])
			require.Equal(t, fmt.Sprintf("%d.%02d", o.AmountMinor/100, o.AmountMinor%100), biz["total_amount"])
			require.Equal(t, o.PayBefore.Time.In(time.FixedZone("UTC+8", 8*60*60)).Format(time.DateTime), biz["time_expire"])
			if calls == 1 {
				redirect, err := s.Checkout(ctx, o.ID, o.OwnerID)
				require.NoError(t, err)
				wap, err := s.CheckoutWithMethod(ctx, o.ID, o.OwnerID, "wap")
				require.NoError(t, err)
				require.Equal(t, "wap", wap.Method)
				require.Empty(t, wap.QRCode)
				for name, target := range map[string]string{"page": redirect, "wap": wap.URL} {
					u, err := url.Parse(target)
					require.NoError(t, err)
					require.Equal(t, "alipay.trade."+name+".pay", u.Query().Get("method"))
					require.Equal(t, checkoutOrigin+"/orders?alipay=return&order="+o.ID, u.Query().Get("return_url"))
					var page map[string]string
					require.NoError(t, json.Unmarshal([]byte(u.Query().Get("biz_content")), &page))
					require.Equal(t, a.number, page["out_trade_no"])
				}
				retry, err := s.CheckoutWithMethod(ctx, o.ID, o.OwnerID, "qr")
				require.NoError(t, err)
				require.Equal(t, checkoutCode, retry.QRCode)
			}
			return p.qr(a.number), nil
		}
		result, err := s.CheckoutWithMethod(ctx, o.ID, o.OwnerID, "qr")
		require.NoError(t, err)
		require.Equal(t, 2, calls)
		require.Equal(t, "qr", result.Method)
		require.Empty(t, result.URL)
		require.Equal(t, checkoutCode, result.QRCode)
		require.NotNil(t, result.ExpiresAt)
		require.Equal(t, o.PayBefore.Time.Unix(), result.ExpiresAt.Unix())
		count(t, s, "alipay_attempts", 1)
		count(t, s, "payment_events", 0)
		var audits int
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM audit_log WHERE action='payment.alipay_checkout'").Scan(&audits))
		require.Equal(t, 1, audits)
	})
}

func TestAlipayCheckoutErrors(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, o, p := checkoutFixture(t, pool)
		ctx := t.Context()
		var number string
		for _, tc := range []struct {
			name string
			want error
		}{
			{"timeout", ErrCheckoutUnavailable},
			{"bad signature", ErrCheckoutUnavailable},
			{"wrong order", ErrCheckoutUnavailable},
			{"ACQ.ACCESS_FORBIDDEN", ErrCheckoutPermission},
			{"isv.insufficient-isv-permissions", ErrCheckoutPermission},
			{"private-code", ErrCheckoutUnavailable},
		} {
			p.handle = func(method string, biz map[string]string) (*http.Response, error) {
				require.Equal(t, "alipay.trade.precreate", method)
				if number == "" {
					number = biz["out_trade_no"]
				}
				require.Equal(t, number, biz["out_trade_no"])
				switch tc.name {
				case "timeout":
					return nil, fmt.Errorf("private request: %w", context.DeadlineExceeded)
				case "bad signature":
					raw := `{"alipay_trade_precreate_response":{"code":"40004","sub_code":"ACQ.ACCESS_FORBIDDEN"},"sign":"invalid"}`
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(raw))}, nil
				case "wrong order":
					return p.qr("unrelated"), nil
				default:
					return p.reply(fmt.Sprintf(`{"code":"40004","sub_code":%q,"sub_msg":"private data"}`, tc.name)), nil
				}
			}
			result, err := s.CheckoutWithMethod(ctx, o.ID, o.OwnerID, "qr")
			require.Equal(t, tc.want, err, tc.name)
			require.Zero(t, result)
		}
		p.handle = func(method string, biz map[string]string) (*http.Response, error) {
			require.Equal(t, "alipay.trade.query", method)
			require.Equal(t, number, biz["out_trade_no"])
			return nil, context.DeadlineExceeded
		}
		_, err := s.CheckAlipay(ctx, o.ID, o.OwnerID)
		require.ErrorIs(t, err, ErrPaymentQuery)
		count(t, s, "alipay_attempts", 1)
		count(t, s, "payment_events", 0)
		count(t, s, "entitlements", 0)
	})
}

func TestAlipayCheckoutFirstAttemptRace(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, o, _ := checkoutFixture(t, pool)
		ctx := t.Context()
		var calls [2]struct {
			result CheckoutResult
			err    error
		}
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i, method := range []string{"desktop", "wap"} {
			wg.Go(func() {
				<-start
				calls[i].result, calls[i].err = s.CheckoutWithMethod(ctx, o.ID, o.OwnerID, method)
			})
		}
		close(start)
		wg.Wait()
		a, err := findAttempt(ctx, pool, o.ID)
		require.NoError(t, err)
		for _, call := range calls {
			require.NoError(t, call.err)
			u, err := url.Parse(call.result.URL)
			require.NoError(t, err)
			var biz map[string]string
			require.NoError(t, json.Unmarshal([]byte(u.Query().Get("biz_content")), &biz))
			require.Equal(t, a.number, biz["out_trade_no"])
		}
		count(t, s, "alipay_attempts", 1)
	})
}

func TestAlipayCheckoutRejectsStaleQR(t *testing.T) {
	for _, tc := range []struct {
		change string
		want   error
	}{
		{"paid", ErrConflict},
		{"cancelled", ErrConflict},
		{"expired", ErrConflict},
		{"changed", payments.ErrConflict},
		{"disabled", payments.ErrDisabled},
	} {
		t.Run(tc.change, func(t *testing.T) {
			testdb.Each(t, func(t *testing.T, pool *db.DB) {
				s, o, p := checkoutFixture(t, pool)
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				p.handle = func(method string, biz map[string]string) (*http.Response, error) {
					require.Equal(t, "alipay.trade.precreate", method)
					switch tc.change {
					case "paid":
						form := url.Values{
							"app_id": {"123"}, "seller_id": {"456"}, "out_trade_no": {biz["out_trade_no"]},
							"trade_no": {"T123"}, "trade_status": {"TRADE_SUCCESS"}, "total_amount": {biz["total_amount"]},
						}
						form.Set("sign", p.sign(form.Encode()))
						form.Set("sign_type", "RSA2")
						require.NoError(t, s.ReceiveAlipay(ctx, form))
						require.NoError(t, s.ReceiveAlipay(ctx, form))
					case "cancelled":
						_, err := s.Cancel(ctx, o.ID, o.OwnerID)
						require.NoError(t, err)
					case "expired":
						_, err := pool.ExecContext(ctx, "UPDATE orders SET pay_before=$1 WHERE id=$2", time.Now().UTC().Add(-time.Minute), o.ID)
						require.NoError(t, err)
					case "changed", "disabled":
						require.NoError(t, pool.InTx(ctx, func(tx *sql.Tx) error {
							_, err := payments.Save(ctx, tx, s.key, contract.UpdateAlipaySettings{
								Revision: 2, Enabled: tc.change == "changed", AppID: "123", SellerID: "456", Reason: "测试修改配置",
							})
							return err
						}))
					}
					return p.qr(biz["out_trade_no"]), nil
				}
				result, err := s.CheckoutWithMethod(ctx, o.ID, o.OwnerID, "qr")
				require.ErrorIs(t, err, tc.want)
				require.Zero(t, result)
				if tc.change == "paid" {
					count(t, s, "payment_events", 1)
					count(t, s, "entitlements", 1)
					count(t, s, "delivery_tasks", 1)
				}
			})
		})
	}
}
