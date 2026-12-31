// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/auth"
	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/testdb"
)

func TestAdminAlipaySettings(t *testing.T) {
	app, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	provider, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	private := base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PrivateKey(app))
	public := base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PublicKey(&provider.PublicKey))
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		secret := make([]byte, 32)
		rand.Read(secret)
		orders, err := commerce.New(pool, nil, secret, false)
		require.NoError(t, err)
		accounts := auth.NewStaff(pool, false)
		staff := NewAdmin(pool, accounts, orders, secret)
		customer := New(pool, auth.New(pool, false), orders, secret)

		login := func(role string) *http.Cookie {
			t.Helper()
			password, email := rand.Text(), role+"@example.test"
			hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
			require.NoError(t, err)
			_, err = pool.ExecContext(ctx, `INSERT INTO users(id,email,password_hash,role,support_enabled)
				VALUES ($1,$2,$3,$4,$5)`, uuid.NewString(), email, string(hash), role, role == "user")
			require.NoError(t, err)
			w := httptest.NewRecorder()
			_, err = accounts.Login(w, httptest.NewRequest(http.MethodPost, "/", nil), email, password)
			require.NoError(t, err)
			return w.Result().Cookies()[0]
		}
		admin, support := login("admin"), login("user")
		request := func(handler http.Handler, cookie *http.Cookie, payload any, status int) []byte {
			t.Helper()
			method := http.MethodGet
			var buf bytes.Buffer
			if payload != nil {
				method = http.MethodPost
				require.NoError(t, json.NewEncoder(&buf).Encode(payload))
			}
			r := httptest.NewRequest(method, "/api/admin/payments/alipay", &buf)
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-Requested-With", "XMLHttpRequest")
			r.Header.Set("X-Forwarded-Host", "untrusted.example.test")
			if cookie != nil {
				r.AddCookie(cookie)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			require.Equal(t, status, w.Code)
			out := w.Body.Bytes()
			for _, text := range []string{private[:48], public[:48], "privateKey", "alipayPublicKey", "untrusted.example.test"} {
				require.False(t, bytes.Contains(out, []byte(text)))
			}
			return out
		}
		body := contract.UpdateAlipaySettings{Revision: 1, Enabled: true, AppID: "123", SellerID: "456",
			PrivateKey: &private, AlipayPublicKey: &public, Reason: " 启用沙箱 "}
		for _, payload := range []any{nil, body} {
			request(customer, admin, payload, 404)
			request(staff, nil, payload, 401)
			request(staff, support, payload, 403)
		}

		// Reject missing or excessively long addresses before enabling checkout.
		request(staff, admin, body, 400)
		orders.SetPaymentOrigin("https://" + strings.Repeat("a.", 95) + "example.test")
		request(staff, admin, body, 400)
		origin := "http://localhost:8080"
		orders.SetPaymentOrigin(origin)
		var settings contract.AlipaySettings
		require.NoError(t, json.Unmarshal(request(staff, admin, nil, 200), &settings))
		require.Equal(t, contract.AlipaySettings{Revision: 1, Sandbox: new(true), NotifyURL: origin + commerce.AlipayNotifyPath,
			ReturnURL: origin + "/orders?alipay=return"}, settings)
		invalid := body
		invalid.Reason = " "
		request(staff, admin, invalid, 400)
		invalid = body
		invalid.PrivateKey = new("invalid")
		request(staff, admin, invalid, 400)
		request(staff, admin, map[string]any{"revision": 1, "reason": "缺少开关", "appId": "123", "sellerId": "456"}, 400)
		request(staff, admin, map[string]any{"revision": 1, "enabled": false, "reason": "空密钥", "appId": "", "sellerId": "", "privateKey": nil}, 400)

		written := request(staff, admin, body, 200)
		require.JSONEq(t, string(written), string(request(staff, admin, nil, 200)))
		require.NoError(t, json.Unmarshal(written, &settings))
		require.True(t, settings.HasKeys && settings.Enabled)
		require.Equal(t, 2, settings.Revision)
		require.Contains(t, string(request(staff, admin, body, 409)), "settings_conflict")

		body.Revision, body.Enabled, body.Reason = 2, false, "关闭沙箱"
		body.PrivateKey, body.AlipayPublicKey = nil, nil
		require.NoError(t, json.Unmarshal(request(staff, admin, body, 200), &settings))
		require.True(t, settings.HasKeys)
		require.False(t, settings.Enabled)
		require.Equal(t, 3, settings.Revision)
		var audited, total int
		require.NoError(t, pool.QueryRowContext(ctx, `SELECT
			COUNT(CASE WHEN u.email='admin@example.test' AND a.subject='alipay'
				AND a.detail IN ('启用沙箱','关闭沙箱') THEN 1 END),COUNT(*)
			FROM audit_log a JOIN users u ON u.id=a.actor_id WHERE a.action='payment.alipay_settings'`).Scan(&audited, &total))
		require.Equal(t, 2, audited)
		require.Equal(t, 2, total)

		live := contract.UpdateAlipaySettings{
			Revision: 3, Enabled: true, Sandbox: new(false), ConfirmLive: new(true),
			AppID: "789", SellerID: "765", PrivateKey: &private, AlipayPublicKey: &public, Reason: "正式支付",
		}
		request(staff, admin, live, 400)
		orders.SetPaymentOrigin("https://shop.example.test")
		bad := live
		bad.ConfirmLive = nil
		request(staff, admin, bad, 400)
		var production contract.AlipaySettings
		out := request(staff, admin, live, 200)
		require.JSONEq(t, string(out), string(request(staff, admin, nil, 200)))
		require.NoError(t, json.Unmarshal(out, &production))
		require.Equal(t, new(false), production.Sandbox)
		require.Equal(t, &contract.AlipayCredentialSummary{AppID: "123", SellerID: "456", HasKeys: true}, production.Alternate)
		body.Revision, body.Sandbox, body.Enabled = 4, new(true), true
		var resumed contract.AlipaySettings
		require.NoError(t, json.Unmarshal(request(staff, admin, body, 200), &resumed))
		require.Equal(t, new(true), resumed.Sandbox)
		require.Equal(t, "123", resumed.AppID)
		require.True(t, resumed.Enabled && resumed.HasKeys)
		require.Equal(t, &contract.AlipayCredentialSummary{AppID: "789", SellerID: "765", HasKeys: true}, resumed.Alternate)
	})
}
