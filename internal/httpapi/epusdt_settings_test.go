// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"bytes"
	"crypto/rand"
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

func TestAdminEpusdtSettings(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		secret, err := pool.AppSecret(ctx)
		require.NoError(t, err)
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
		key, replacement := rand.Text(), rand.Text()
		request := func(router http.Handler, cookie *http.Cookie, payload any, status int) contract.EpusdtSettings {
			t.Helper()
			method := http.MethodGet
			var buf bytes.Buffer
			if payload != nil {
				method = http.MethodPost
				require.NoError(t, json.NewEncoder(&buf).Encode(payload))
			}
			r := httptest.NewRequest(method, "/api/admin/payments/epusdt", &buf)
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-Requested-With", "XMLHttpRequest")
			r.Header.Set("X-Forwarded-Host", "untrusted.example.test")
			if cookie != nil {
				r.AddCookie(cookie)
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			require.Equal(t, status, w.Code)
			for _, text := range []string{key[:8], replacement[:8], "secretKey", "untrusted.example.test"} {
				require.False(t, bytes.Contains(w.Body.Bytes(), []byte(text)))
			}
			var settings contract.EpusdtSettings
			if status == http.StatusOK {
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &settings))
			}
			return settings
		}
		body := contract.UpdateEpusdtSettings{
			Revision: 1, Enabled: true, GatewayURL: "https://pay.example.test", PID: "merchant",
			SecretKey: &key, ConfirmLive: new(true), Reason: " 启用收款 ",
		}
		checkSite := func(enabled bool) {
			t.Helper()
			w := httptest.NewRecorder()
			customer.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/site", nil))
			require.Equal(t, 200, w.Code)
			var site contract.SiteSettings
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &site))
			if enabled {
				require.Equal(t, new(true), site.EpusdtLive)
				require.Equal(t, &body.GatewayURL, site.EpusdtOrigin)
			} else {
				require.Nil(t, site.EpusdtLive)
				require.Nil(t, site.EpusdtOrigin)
			}
			for _, text := range []string{key[:8], replacement[:8], "secretKey", "hasSecret", "pid", "merchant"} {
				require.False(t, bytes.Contains(w.Body.Bytes(), []byte(text)))
			}
		}
		for _, payload := range []any{nil, body} {
			request(customer, admin, payload, 404)
			request(staff, nil, payload, 401)
			request(staff, support, payload, 403)
		}
		for _, origin := range []string{"", "http://shop.example.test", "https://u:p@shop.example.test", "https://localhost", "https://10.0.0.1"} {
			orders.SetPaymentOrigin(origin)
			request(staff, admin, body, 400)
		}
		const origin = "https://shop.example.test"
		orders.SetPaymentOrigin(origin)
		checkSite(false)
		want := contract.EpusdtSettings{
			Revision: 1, NotifyURL: origin + commerce.EpusdtNotifyPath, ReturnURL: origin + "/orders?epusdt=return",
		}
		require.Equal(t, want, request(staff, admin, nil, 200))
		for _, raw := range []string{
			`{"revision":1,"gatewayUrl":"","pid":"","reason":"缺少开关"}`,
			`{"revision":1,"enabled":false,"gatewayUrl":"","pid":"","sandbox":true,"reason":"无沙箱"}`,
			`{"revision":1,"enabled":false,"gatewayUrl":"","pid":"","secretKey":null,"reason":"空密钥"}`,
			`{"revision":1,"enabled":false,"gatewayUrl":"","pid":"","pid":"","reason":"重复商户"}`,
			`{"revision":1,"enabled":false,"gatewayUrl":"","pid":"","confirmLive":true,"confirmLive":false,"reason":"重复确认"}`,
		} {
			request(staff, admin, json.RawMessage(raw), 400)
		}
		bad := body
		bad.Reason = " "
		request(staff, admin, bad, 400)
		bad = body
		bad.ConfirmLive = nil
		request(staff, admin, bad, 400)
		want.Revision, want.Enabled, want.HasSecret, want.GatewayURL, want.PID = 2, true, true, body.GatewayURL, body.PID
		require.Equal(t, want, request(staff, admin, body, 200))
		require.Equal(t, want, request(staff, admin, nil, 200))
		checkSite(true)
		orders.SetPaymentOrigin("http://localhost:8080")
		checkSite(false)
		orders.SetPaymentOrigin(origin)

		// Public callbacks have no browser session. Unsigned input for a real
		// attempt must fail even when it supplies a known merchant reference.
		var owner string
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT id FROM users WHERE email='user@example.test'").Scan(&owner))
		order, err := orders.Create(ctx, commerce.Purchase{Owner: owner, Kind: "purchase", Plan: "duo", Request: rand.Text()})
		require.NoError(t, err)
		number := strings.ReplaceAll(uuid.NewString(), "-", "")
		_, err = pool.ExecContext(ctx, "INSERT INTO epusdt_attempts(order_id,revision,merchant_no) VALUES($1,$2,$3)", order.ID, want.Revision, number)
		require.NoError(t, err)
		notify := func(router http.Handler, raw string, status int) {
			t.Helper()
			r := httptest.NewRequest(http.MethodPost, commerce.EpusdtNotifyPath, strings.NewReader(raw))
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			require.Equal(t, status, w.Code)
			require.NotEqual(t, "ok", w.Body.String())
		}
		unsigned := `{"order_id":"` + number + `","pid":"merchant","amount":19,"actual_amount":2.5,"status":2}`
		notify(staff, unsigned, 404)
		notify(customer, "{", 400)
		notify(customer, unsigned, 400)
		request(staff, admin, body, 409)
		body.Revision, body.SecretKey = 2, &replacement
		for _, reason := range []string{key[:8], replacement[:8]} {
			body.Reason = "切换 " + reason
			request(staff, admin, body, 400)
		}
		body.Reason = "更新密钥"
		want.Revision++
		require.Equal(t, want, request(staff, admin, body, 200))
		// Switching off must still work if the customer origin is unavailable.
		orders.SetPaymentOrigin("")
		body.Revision, body.Enabled, body.SecretKey, body.ConfirmLive, body.Reason = 3, false, nil, nil, "暂时停用"
		want.Revision, want.Enabled, want.NotifyURL, want.ReturnURL = 4, false, "", ""
		require.Equal(t, want, request(staff, admin, body, 200))
		orders.SetPaymentOrigin(origin)
		checkSite(false)
		var audited, total int
		require.NoError(t, pool.QueryRowContext(ctx, `SELECT
			COUNT(CASE WHEN u.email='admin@example.test' AND a.subject='epusdt'
				AND a.detail IN ('【正式 · 启用】启用收款','【正式 · 启用】更新密钥','【正式 · 停用】暂时停用') THEN 1 END),COUNT(*)
			FROM audit_log a JOIN users u ON u.id=a.actor_id WHERE a.action='payment.epusdt_settings'`).Scan(&audited, &total))
		require.Equal(t, 3, audited)
		require.Equal(t, 3, total)
	})
}
