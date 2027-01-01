// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package auth

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/testdb"
)

const (
	accountEmail = "owner@example.test"
	oldPassword  = "original demo password"
	newPassword  = "updated demo password"
	testAgent    = "Mozilla/5.0 (Windows NT 10.0; test-private) Chrome/123.0 Safari/537.36 Edg/123.0"
)

func TestDeviceLabel(t *testing.T) {
	for _, tc := range []struct{ agent, want string }{
		{"", "未知设备"},
		{"test-private example.invalid", "未知设备"},
		{testAgent, "Windows · Edge"},
		{"Linux; Android 14 Chrome/123.0 Mobile Safari/537.36", "Android · Chrome"},
		{"iPhone; CPU iPhone OS 17 CriOS/124.0 Safari/604.1", "iOS · Chrome"},
		{"iPad; CPU OS 17 FxiOS/124.0 Safari/604.1", "iOS · Firefox"},
		{"Macintosh; Intel Mac OS X Version/17.0 Safari/605.1", "macOS · Safari"},
		{"Linux Firefox/124.0", "Linux · Firefox"},
	} {
		require.Equal(t, tc.want, deviceLabel(tc.agent))
	}
}

func browserCookie(t *testing.T, s *Service, w *httptest.ResponseRecorder) *http.Request {
	t.Helper()
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != s.CookieName() || !cookies[0].HttpOnly || !cookies[0].Secure ||
		cookies[0].SameSite != http.SameSiteLaxMode || cookies[0].MaxAge != int(sessionTTL.Seconds()) {
		t.Fatal("invalid session cookie attributes")
	}
	r := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	r.AddCookie(cookies[0])
	r.Header.Set("User-Agent", testAgent)
	return r
}

func signInBrowser(t *testing.T, s *Service, email string, register bool) (User, *http.Request) {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Header.Set("User-Agent", testAgent)
	w := httptest.NewRecorder()
	signIn := s.Login
	if register {
		signIn = s.Register
	}
	user, err := signIn(w, r, email, oldPassword)
	require.NoError(t, err)
	return user, browserCookie(t, s, w)
}

func currentSession(t *testing.T, s *Service, r *http.Request, id string, count int) Session {
	t.Helper()
	items, err := s.Sessions(r, id)
	require.NoError(t, err)
	require.Equal(t, count, len(items))
	for i, item := range items {
		require.Equal(t, i == 0, item.Current)
		require.True(t, item.ExpiresAt.After(item.CreatedAt))
		require.True(t, len(item.ID) == 32 && item.Device == "Windows · Edge")
	}
	return items[0]
}

func TestSessionOwnershipAndRevocation(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s := New(pool, true)
		u, first := signInBrowser(t, s, accountEmail, true)
		_, second := signInBrowser(t, s, accountEmail, false)
		_, third := signInBrowser(t, s, accountEmail, false)
		_, expired := signInBrowser(t, s, accountEmail, false)
		other, unrelated := signInBrowser(t, s, "other@example.test", true)
		expiredID := currentSession(t, s, expired, u.ID, 4).ID
		now := time.Now().UTC()
		_, err := pool.ExecContext(ctx, "UPDATE auth_sessions SET created_at=$2,expires_at=$3 WHERE public_id=$1",
			expiredID, now.Add(-2*time.Hour), now.Add(-time.Hour))
		require.NoError(t, err)
		_, err = s.Sessions(expired, u.ID)
		require.ErrorIs(t, err, ErrUnauthorized)
		_, err = s.Sessions(unrelated, u.ID)
		require.ErrorIs(t, err, ErrUnauthorized)
		_, err = s.RevokeSession(unrelated, u.ID, "")
		require.ErrorIs(t, err, ErrUnauthorized)

		self := currentSession(t, s, first, u.ID, 3)
		target := currentSession(t, s, second, u.ID, 3)
		foreign := currentSession(t, s, unrelated, other.ID, 1)
		_, err = s.RevokeSession(first, u.ID, self.ID)
		require.ErrorIs(t, err, ErrInvalid)
		for _, id := range []string{foreign.ID, expiredID, "missing"} {
			_, err = s.RevokeSession(first, u.ID, id)
			require.ErrorIs(t, err, sql.ErrNoRows)
		}
		n, err := s.RevokeSession(first, u.ID, target.ID)
		require.NoError(t, err)
		require.Equal(t, int64(1), n)
		_, err = s.RevokeSession(first, u.ID, target.ID)
		require.ErrorIs(t, err, sql.ErrNoRows)
		_, err = s.Current(second)
		require.ErrorIs(t, err, ErrUnauthorized)
		currentSession(t, s, third, u.ID, 2)
		_, fourth := signInBrowser(t, s, accountEmail, false)
		n, err = s.RevokeSession(first, u.ID, "")
		require.NoError(t, err)
		require.Equal(t, int64(2), n)
		n, err = s.RevokeSession(first, u.ID, "")
		require.NoError(t, err)
		require.Zero(t, n)
		for _, r := range []*http.Request{third, fourth} {
			_, err = s.Current(r)
			require.ErrorIs(t, err, ErrUnauthorized)
		}
		require.True(t, self.ID == currentSession(t, s, first, u.ID, 1).ID)
		currentSession(t, s, unrelated, other.ID, 1)
		var audited int
		require.NoError(t, pool.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_log WHERE actor_id=$1 AND subject=$2 AND
			((action='session.revoke' AND detail='count=1') OR (action='session.revoke_others' AND detail='count=2'))`, u.ID, u.ID).Scan(&audited))
		require.Equal(t, 2, audited)
	})
}

func TestChangePasswordRollbackAndRotation(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s := New(pool, true)
		u, first := signInBrowser(t, s, accountEmail, true)
		_, second := signInBrowser(t, s, accountEmail, false)
		before := currentSession(t, s, first, u.ID, 2)
		w := httptest.NewRecorder()
		for _, invalid := range []string{"", "too few", oldPassword, strings.Repeat("好", 25)} {
			require.ErrorIs(t, s.ChangePassword(w, first, u.ID, oldPassword, invalid), ErrInvalid)
		}
		require.ErrorIs(t, s.ChangePassword(w, first, u.ID, "wrong password", newPassword), ErrWrongPassword)
		// Abort the transaction after both the new session and the alert.
		fail := "ALTER TABLE audit_log ADD CONSTRAINT reject_password CHECK (action <> 'account.password')"
		restore := "ALTER TABLE audit_log DROP CONSTRAINT reject_password"
		if pool.SQLite() {
			fail = `CREATE TRIGGER reject_password BEFORE INSERT ON audit_log WHEN NEW.action='account.password'
				BEGIN SELECT RAISE(ABORT,'test failure'); END`
			restore = "DROP TRIGGER reject_password"
		}
		_, err := pool.ExecContext(ctx, fail)
		require.NoError(t, err)
		require.Error(t, s.ChangePassword(w, first, u.ID, oldPassword, newPassword))
		require.True(t, w.Header().Get("Set-Cookie") == "")
		_, err = pool.ExecContext(ctx, restore)
		require.NoError(t, err)
		require.NoError(t, s.CheckPassword(ctx, u.ID, oldPassword))
		currentSession(t, s, second, u.ID, 2)
		var count int
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT COUNT(*) FROM notifications").Scan(&count))
		require.Zero(t, count)

		require.NoError(t, s.ChangePassword(w, first, u.ID, oldPassword, newPassword))
		replacement := browserCookie(t, s, w)
		require.True(t, before.ID != currentSession(t, s, replacement, u.ID, 1).ID)
		for _, old := range []*http.Request{first, second} {
			_, err = s.Current(old)
			require.ErrorIs(t, err, ErrUnauthorized)
		}
		require.ErrorIs(t, s.ChangePassword(httptest.NewRecorder(), second, u.ID, newPassword, oldPassword), ErrUnauthorized)
		require.ErrorIs(t, s.CheckPassword(ctx, u.ID, oldPassword), ErrUnauthorized)
		require.NoError(t, s.CheckPassword(ctx, u.ID, newPassword))
		require.NoError(t, pool.QueryRowContext(ctx, `SELECT COUNT(*) FROM notifications
			WHERE owner_id=$1 AND kind='account.password' AND resource_id=$2 AND label='账号安全'`, u.ID, u.ID).Scan(&count))
		require.Equal(t, 1, count)
		require.NoError(t, pool.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_log
			WHERE actor_id=$1 AND subject=$2 AND action='account.password' AND detail=''`, u.ID, u.ID).Scan(&count))
		require.Equal(t, 1, count)
		// Existing password confirmations and password changes share a limit.
		for range 10 {
			s.limits.allow("confirm:"+u.ID, 10, time.Now())
		}
		require.ErrorIs(t, s.ChangePassword(httptest.NewRecorder(), replacement, u.ID, newPassword, oldPassword), ErrRateLimit)
	})
}

func TestConcurrentRevokeOthers(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s := New(pool, true)
		u, first := signInBrowser(t, s, accountEmail, true)
		_, second := signInBrowser(t, s, accountEmail, false)
		type result struct {
			caller *http.Request
			n      int64
			err    error
		}
		start := make(chan struct{})
		done := make(chan result, 2)
		for _, caller := range []*http.Request{first, second} {
			go func() {
				<-start
				n, err := s.RevokeSession(caller, u.ID, "")
				done <- result{caller, n, err}
			}()
		}
		close(start)
		win, lose := <-done, <-done
		if win.err != nil {
			win, lose = lose, win
		}
		require.NoError(t, win.err)
		require.Equal(t, int64(1), win.n)
		require.ErrorIs(t, lose.err, ErrUnauthorized)
		require.Zero(t, lose.n)
		currentSession(t, s, win.caller, u.ID, 1)
	})
}

func TestConcurrentPasswordChangeAndLogin(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s := New(pool, true)
		u, first := signInBrowser(t, s, accountEmail, true)
		_, second := signInBrowser(t, s, accountEmail, false)
		type result struct {
			w   *httptest.ResponseRecorder
			err error
		}
		start := make(chan struct{})
		changes := make(chan result, 2)
		login := make(chan result, 1)
		for _, r := range []*http.Request{first, second} {
			go func() {
				<-start
				w := httptest.NewRecorder()
				changes <- result{w, s.ChangePassword(w, r, u.ID, oldPassword, newPassword)}
			}()
		}
		go func() {
			<-start
			w := httptest.NewRecorder()
			_, err := s.Login(w, httptest.NewRequest(http.MethodPost, "/", nil), accountEmail, oldPassword)
			login <- result{w, err}
		}()
		close(start)
		win, lose, old := <-changes, <-changes, <-login
		if win.err != nil {
			win, lose = lose, win
		}
		require.NoError(t, win.err)
		require.ErrorIs(t, lose.err, ErrUnauthorized)
		require.True(t, lose.w.Header().Get("Set-Cookie") == "")
		// A login may precede the change. Its session cannot survive it.
		if old.err == nil {
			_, err := s.Current(browserCookie(t, s, old.w))
			require.ErrorIs(t, err, ErrUnauthorized)
		} else {
			require.ErrorIs(t, old.err, ErrUnauthorized)
		}
		currentSession(t, s, browserCookie(t, s, win.w), u.ID, 1)
		var count int
		require.NoError(t, pool.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM notifications WHERE kind='account.password'").Scan(&count))
		require.Equal(t, 1, count)
	})
}
