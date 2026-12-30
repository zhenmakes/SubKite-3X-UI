// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/auth"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/httpapi"
	"subkite.local/subscriptions/internal/testdb"
)

func setupBrowser(t *testing.T, pool *db.DB, cfg httpapi.SetupConfig) *browser {
	t.Helper()
	key, err := pool.AppSecret(t.Context())
	require.NoError(t, err)
	server := httptest.NewServer(httpapi.NewAdmin(pool, auth.NewStaff(pool, false), nil, key, cfg))
	t.Cleanup(server.Close)
	return newBrowser(t, server.URL)
}

func setupProblem(t *testing.T, b *browser, req contract.SetupRequest, status int, code string) {
	t.Helper()
	data := b.request(t, "POST", "/api/setup", req, status)
	var result contract.Error
	require.NoError(t, json.Unmarshal(data, &result))
	require.Equal(t, code, result.Code)
}

func TestSetupLifecycle(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		b := setupBrowser(t, pool, httpapi.SetupConfig{})
		status := func() contract.SetupStatus {
			return fetch[contract.SetupStatus](t, b, "GET", "/api/setup", nil)
		}
		require.Equal(t, contract.SetupStatus{Database: pool.DriverName(), WebSetupAllowed: true}, status())
		req := contract.SetupRequest{Email: "first@example.test", Password: rand.Text()}
		user := newBrowser(t, userOrigin(t, pool))
		user.request(t, "POST", "/api/auth/register", req, 403)
		setupProblem(t, b, contract.SetupRequest{Email: req.Email, Password: "short"}, 400, "invalid")
		setupProblem(t, b, contract.SetupRequest{Email: "invalid", Password: req.Password}, 400, "invalid")

		// A preexisting customer can't be promoted by claiming the same email.
		_, err := pool.ExecContext(ctx, "INSERT INTO users(id,email,password_hash) VALUES($1,$2,'unused')", uuid.NewString(), req.Email)
		require.NoError(t, err)
		setupProblem(t, b, req, 409, "account_exists")
		require.False(t, status().Initialized)
		b.request(t, "GET", "/api/me", nil, 401)

		req.Email = "admin@example.test"
		admin := fetch[contract.User](t, b, "POST", "/api/setup", req)
		require.Equal(t, "admin", admin.Role)
		require.Equal(t, req.Email, admin.Email)
		require.Equal(t, admin, fetch[contract.User](t, b, "GET", "/api/me", nil))
		require.Equal(t, contract.SetupStatus{Initialized: true, Database: pool.DriverName()}, status())
		setupProblem(t, b, req, 409, "setup_complete")
		other := newBrowser(t, user.origin)
		register(t, other)
		other.request(t, "GET", "/api/admin/users", nil, 404)
		b.request(t, "GET", "/api/admin/users", nil, 200)

		// The marker survives a restart even if no user still has admin rights.
		_, err = pool.ExecContext(ctx, "UPDATE users SET role='user' WHERE id=$1", admin.ID)
		require.NoError(t, err)
		restarted := setupBrowser(t, pool, httpapi.SetupConfig{})
		setupProblem(t, restarted, req, 409, "setup_complete")
	})
}

func TestSetupCLIAndExistingAdmin(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		accounts := auth.NewStaff(pool, false)
		req := contract.SetupRequest{Email: "operator@example.test", Password: rand.Text()}
		for range 2 {
			require.NoError(t, accounts.EnsureAdmin(ctx, req.Email, req.Password))
		}
		var initialized bool
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT initialized FROM installation WHERE id=1").Scan(&initialized))
		require.True(t, initialized)
		b := setupBrowser(t, pool, httpapi.SetupConfig{PublicURL: "https://example.test"})
		setupProblem(t, b, req, 409, "setup_complete")
		register(t, newBrowser(t, userOrigin(t, pool)))

		// A stale marker during a rolling upgrade cannot expose a fresh wizard,
		// even when the administrator account has been disabled.
		_, err := pool.ExecContext(ctx, "UPDATE installation SET initialized=false WHERE id=1")
		require.NoError(t, err)
		_, err = pool.ExecContext(ctx, "UPDATE users SET disabled_at=CURRENT_TIMESTAMP WHERE role='admin'")
		require.NoError(t, err)
		require.ErrorIs(t, accounts.EnsureAdmin(ctx, req.Email, req.Password), auth.ErrConflict)
		b = setupBrowser(t, pool, httpapi.SetupConfig{})
		require.True(t, fetch[contract.SetupStatus](t, b, "GET", "/api/setup", nil).Initialized)
		setupProblem(t, b, req, 409, "setup_complete")
	})
}

func TestSetupToken(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		cfg := httpapi.SetupConfig{PublicURL: "https://example.test"}
		req := contract.SetupRequest{Email: "installer@example.test", Password: rand.Text()}
		b := setupBrowser(t, pool, cfg)
		require.False(t, fetch[contract.SetupStatus](t, b, "GET", "/api/setup", nil).WebSetupAllowed)
		setupProblem(t, b, req, 403, "setup_forbidden")

		cfg.Token = rand.Text()
		b = setupBrowser(t, pool, cfg)
		data := b.request(t, "GET", "/api/setup", nil, 200)
		require.False(t, bytes.Contains(data, []byte(cfg.Token)))
		var status contract.SetupStatus
		require.NoError(t, json.Unmarshal(data, &status))
		require.Equal(t, contract.SetupStatus{Database: pool.DriverName(), TokenRequired: true, WebSetupAllowed: true}, status)
		setupProblem(t, b, req, 403, "invalid_token")
		wrong := rand.Text()
		req.Token = &wrong
		for range 11 {
			setupProblem(t, b, req, 403, "invalid_token")
		}
		req.Token = &cfg.Token
		setupProblem(t, b, req, 429, "rate_limit")
		b = setupBrowser(t, pool, cfg)
		admin := fetch[contract.User](t, b, "POST", "/api/setup", req)
		require.Equal(t, "admin", admin.Role)
		require.Equal(t, contract.SetupStatus{Initialized: true, Database: pool.DriverName()}, fetch[contract.SetupStatus](t, b, "GET", "/api/setup", nil))
	})
}

func setupRequest(data []byte) *http.Request {
	r := httptest.NewRequest("POST", "http://localhost/api/setup", bytes.NewReader(data))
	r.RemoteAddr = "127.0.0.1:12345"
	r.Header.Set("X-Requested-With", "XMLHttpRequest")
	r.Header.Set("Origin", "http://localhost")
	r.Header.Set("Content-Type", "application/json")
	return r
}

func TestSetupAccess(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		accounts := auth.NewStaff(pool, false)
		direct := httpapi.NewAdmin(pool, accounts, nil, nil)
		proxy := httpapi.NewAdmin(pool, accounts, nil, nil, httpapi.SetupConfig{LocalProxy: true, PublicURL: "http://localhost:8080"})
		for _, tc := range []struct {
			name    string
			handler http.Handler
			change  func(*http.Request)
		}{
			{"non-local peer", direct, func(r *http.Request) { r.RemoteAddr = "192.0.2.1:80" }},
			{"spoofed proxy", direct, func(r *http.Request) {
				r.RemoteAddr = "192.0.2.1:80"
				r.Header.Set("X-Forwarded-For", "127.0.0.1")
			}},
			{"public peer behind local proxy", proxy, func(r *http.Request) { r.RemoteAddr = "192.0.2.1:80" }},
			{"unexpected proxy", direct, func(r *http.Request) { r.Header.Set("X-Forwarded-For", "192.0.2.1") }},
			{"public host", proxy, func(r *http.Request) {
				r.Host = "public.example.test"
				r.Header.Set("Origin", "http://public.example.test")
			}},
			{"forwarded public host", proxy, func(r *http.Request) { r.Header.Set("X-Forwarded-Host", "public.example.test") }},
			{"cross origin", direct, func(r *http.Request) { r.Header.Set("Origin", "https://other.example.test") }},
			{"missing CSRF header", direct, func(r *http.Request) { r.Header.Del("X-Requested-With") }},
		} {
			t.Run(tc.name, func(t *testing.T) {
				r := setupRequest(nil)
				tc.change(r)
				w := httptest.NewRecorder()
				tc.handler.ServeHTTP(w, r)
				require.Equal(t, 403, w.Code)
			})
		}

		// Compose exposes just the web container on loopback. Its TCP address
		// on the application's private network is not the browser's address.
		r := httptest.NewRequest("GET", "http://[::1]:8080/api/setup", nil)
		r.RemoteAddr = "172.18.0.2:80"
		r.Header.Set("X-Forwarded-Host", "[::1]:8080")
		w := httptest.NewRecorder()
		proxy.ServeHTTP(w, r)
		require.Equal(t, 200, w.Code)
		var result contract.SetupStatus
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
		require.True(t, result.WebSetupAllowed)
	})
}

func TestSetupConcurrent(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		handler := httpapi.NewAdmin(pool, auth.NewStaff(pool, false), nil, nil)
		const requests = 5
		replies := make(chan *httptest.ResponseRecorder, requests)
		for i := range requests {
			data, err := json.Marshal(contract.SetupRequest{Email: fmt.Sprintf("admin%d@example.test", i), Password: rand.Text()})
			require.NoError(t, err)
			go func() {
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, setupRequest(data))
				replies <- w
			}()
		}
		success := 0
		for range requests {
			w := <-replies
			if w.Code == 200 {
				success++
				require.Equal(t, 1, len(w.Header().Values("Set-Cookie")))
			} else {
				require.Equal(t, 409, w.Code)
				require.Equal(t, 0, len(w.Header().Values("Set-Cookie")))
			}
		}
		require.Equal(t, 1, success)
		for _, query := range []string{
			"SELECT count(*) FROM users WHERE role='admin'",
			"SELECT count(*) FROM auth_sessions",
			"SELECT count(*) FROM audit_log WHERE action='admin.created' AND detail='web'",
		} {
			var count int
			require.NoError(t, pool.QueryRowContext(t.Context(), query).Scan(&count))
			require.Equal(t, 1, count)
		}
	})
}

func TestSetupSessionFailureRollsBack(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		// Simulate a failure after creating the account but before issuing a cookie.
		_, err := pool.ExecContext(t.Context(), "ALTER TABLE auth_sessions RENAME TO unavailable_sessions")
		require.NoError(t, err)
		data, err := json.Marshal(contract.SetupRequest{Email: "admin@example.test", Password: rand.Text()})
		require.NoError(t, err)
		handler := httpapi.NewAdmin(pool, auth.NewStaff(pool, false), nil, nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, setupRequest(data))
		require.Equal(t, 500, w.Code)
		require.Equal(t, 0, len(w.Header().Values("Set-Cookie")))
		var rolledBack bool
		require.NoError(t, pool.QueryRowContext(t.Context(), `SELECT NOT initialized AND NOT EXISTS (SELECT 1 FROM users)
        AND NOT EXISTS (SELECT 1 FROM audit_log) FROM installation WHERE id=1`).Scan(&rolledBack))
		require.True(t, rolledBack)
	})
}
