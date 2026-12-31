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

func TestAdminStripeSettings(t *testing.T) {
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
		key, webhook, next := "rk_test_"+rand.Text(), "whsec_"+rand.Text(), "sk_test_"+rand.Text()
		request := func(router http.Handler, cookie *http.Cookie, payload any, status int) contract.StripeSettings {
			t.Helper()
			method := http.MethodGet
			var buf bytes.Buffer
			if payload != nil {
				method = http.MethodPost
				require.NoError(t, json.NewEncoder(&buf).Encode(payload))
			}
			r := httptest.NewRequest(method, "/api/admin/payments/stripe", &buf)
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-Requested-With", "XMLHttpRequest")
			r.Header.Set("X-Forwarded-Host", "untrusted.example.test")
			if cookie != nil {
				r.AddCookie(cookie)
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			require.Equal(t, status, w.Code)
			for _, text := range []string{key[10:20], webhook[8:18], next[10:20], "apiKey", "webhookSecret", "untrusted.example.test"} {
				require.False(t, bytes.Contains(w.Body.Bytes(), []byte(text)))
			}
			var settings contract.StripeSettings
			if status == http.StatusOK {
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &settings))
			}
			return settings
		}
		body := contract.UpdateStripeSettings{
			Revision: 1, Enabled: true, APIKey: &key, WebhookSecret: &webhook, Reason: " 启用测试 ",
		}
		for _, payload := range []any{nil, body} {
			request(customer, admin, payload, 404)
			request(staff, nil, payload, 401)
			request(staff, support, payload, 403)
		}
		for _, origin := range []string{"", "http://shop.example.test", "http://localhost.example.test"} {
			orders.SetPaymentOrigin(origin)
			request(staff, admin, body, 400)
		}
		const origin = "https://shop.example.test"
		orders.SetPaymentOrigin(origin)
		want := contract.StripeSettings{
			Revision: 1, Sandbox: new(true), WebhookURL: origin + commerce.StripeWebhookPath, ReturnURL: origin + "/orders?stripe=return",
		}
		require.Equal(t, want, request(staff, admin, nil, 200))
		request(staff, admin, map[string]any{"revision": 1, "reason": "缺少开关"}, 400)
		request(staff, admin, map[string]any{"revision": 1, "enabled": false, "reason": "无效密钥", "apiKey": nil}, 400)
		bad := body
		bad.Reason = " "
		request(staff, admin, bad, 400)
		bad = body
		bad.APIKey = new("pk_test_" + rand.Text())
		request(staff, admin, bad, 400)

		want.Revision, want.Enabled, want.HasKey, want.HasWebhookSecret = 2, true, true, true
		require.Equal(t, want, request(staff, admin, body, 200))
		require.Equal(t, want, request(staff, admin, nil, 200))
		request(staff, admin, body, 409)
		update := contract.UpdateStripeSettings{Revision: 2, Enabled: true, APIKey: &next, Reason: "切换测试账户"}
		request(staff, admin, update, 400)
		request(staff, admin, map[string]any{"revision": 2, "enabled": false, "reason": "清除签名", "webhookSecret": nil}, 400)
		update.WebhookSecret = new("")
		for _, part := range []string{key[10:20], webhook[8:18], next[10:20]} {
			bad = update
			bad.Reason = "替换 " + part
			request(staff, admin, bad, 400)
		}
		want.Revision, want.HasWebhookSecret = 3, false
		require.Equal(t, want, request(staff, admin, update, 200))

		// An invalidated public origin must never prevent an emergency switch-off.
		orders.SetPaymentOrigin("")
		disable := contract.UpdateStripeSettings{Revision: 3, Enabled: false, Reason: "暂时停用"}
		want = contract.StripeSettings{Revision: 4, Sandbox: new(true), HasKey: true}
		require.Equal(t, want, request(staff, admin, disable, 200))
		orders.SetPaymentOrigin("http://127.0.0.1:8080")
		restart := contract.UpdateStripeSettings{Revision: 4, Enabled: true, Reason: "本地测试"}
		got := request(staff, admin, restart, 200)
		require.True(t, got.Enabled && got.HasKey && !got.HasWebhookSecret)
		require.Equal(t, 5, got.Revision)

		var audited, total int
		require.NoError(t, pool.QueryRowContext(ctx, `SELECT
			COUNT(CASE WHEN u.email='admin@example.test' AND a.subject='stripe'
				AND a.detail IN ('启用测试','切换测试账户','暂时停用','本地测试') THEN 1 END),COUNT(*)
			FROM audit_log a JOIN users u ON u.id=a.actor_id WHERE a.action='payment.stripe_settings'`).Scan(&audited, &total))
		require.Equal(t, 4, audited)
		require.Equal(t, 4, total)

		live := contract.UpdateStripeSettings{
			Revision: 5, Enabled: true, Sandbox: new(false), ConfirmLive: new(true),
			APIKey: new("rk_live_" + rand.Text()), WebhookSecret: new("whsec_" + rand.Text()), Reason: "正式收款",
		}
		for _, source := range []string{"http://localhost:8080", "https://localhost", "https://127.0.0.2", "https://[::1]", "https://shop.local", "https://10.0.0.1"} {
			orders.SetPaymentOrigin(source)
			request(staff, admin, live, 400)
		}
		orders.SetPaymentOrigin(origin)
		for _, payload := range []string{
			`{"revision":5,"enabled":false,"sandbox":null,"reason":"空环境"}`,
			`{"revision":5,"enabled":false,"sandbox":false,"sandbox":true,"reason":"重复环境"}`,
			`{"revision":5,"enabled":false,"confirmLive":false,"confirmLive":true,"reason":"重复确认"}`,
		} {
			request(staff, admin, json.RawMessage(payload), 400)
		}
		confirmed := request(staff, admin, live, 200)
		require.Equal(t, new(false), confirmed.Sandbox)
		require.True(t, confirmed.Enabled && confirmed.HasWebhookSecret && confirmed.HasKey)
		require.Equal(t, &contract.StripeCredentialSummary{HasKey: true}, confirmed.Alternate)
		require.Equal(t, confirmed, request(staff, admin, nil, 200))
		orders.SetPaymentOrigin("")
		disable.Revision = 6
		request(staff, admin, disable, 400)
		disable.Sandbox = new(false)
		stopped := request(staff, admin, disable, 200)
		require.False(t, stopped.Enabled)
		require.True(t, stopped.HasKey && stopped.HasWebhookSecret)
		require.Equal(t, new(false), stopped.Sandbox)
		orders.SetPaymentOrigin("http://localhost:8080")
		restart.Sandbox, restart.Revision = new(true), 7
		resumed := request(staff, admin, restart, 200)
		require.Equal(t, new(true), resumed.Sandbox)
		require.True(t, resumed.Enabled && resumed.HasKey && !resumed.HasWebhookSecret)
		require.Equal(t, &contract.StripeCredentialSummary{HasKey: true, HasWebhookSecret: true}, resumed.Alternate)
		var detail string
		require.NoError(t, pool.QueryRowContext(ctx, `SELECT detail FROM audit_log
			WHERE action='payment.stripe_settings' AND detail LIKE '%正式收款'`).Scan(&detail))
		require.Contains(t, detail, "正式 · 启用")
	})
}
