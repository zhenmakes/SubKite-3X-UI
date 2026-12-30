// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/testdb"
)

func setSupport(t *testing.T, pool *db.DB, userID string, enabled bool) {
	t.Helper()
	_, err := pool.ExecContext(t.Context(),
		"UPDATE users SET support_enabled=$2,support_revision=support_revision+1 WHERE id=$1", userID, enabled)
	require.NoError(t, err)
}

func TestSupportGrantRequiresFreshLogin(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s := New(pool, true)
		user, initial := signInBrowser(t, s, accountEmail, true)
		require.Equal(t, "user", user.Role)
		_, other := signInBrowser(t, s, accountEmail, false)
		stale := func(requests ...*http.Request) {
			t.Helper()
			for _, r := range requests {
				_, err := s.Current(r)
				require.ErrorIs(t, err, ErrUnauthorized)
				_, err = s.Sessions(r, user.ID)
				require.ErrorIs(t, err, ErrUnauthorized)
			}
		}
		setSupport(t, pool, user.ID, true)
		stale(initial, other)
		operator, staff := signInBrowser(t, s, accountEmail, false)
		require.Equal(t, "support", operator.Role)
		current, err := s.Current(staff)
		require.NoError(t, err)
		require.Equal(t, operator, current)
		var role string
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT role FROM users WHERE id=$1", user.ID).Scan(&role))
		require.Equal(t, "user", role)
		require.ErrorIs(t, s.EnsureAdmin(ctx, accountEmail, oldPassword), ErrConflict)

		setSupport(t, pool, user.ID, false)
		stale(staff)
		ordinary, normal := signInBrowser(t, s, accountEmail, false)
		require.Equal(t, user, ordinary)
		setSupport(t, pool, user.ID, true)
		// Re-granting the same capability cannot revive a cookie issued
		// during a previous grant or either ordinary user session.
		stale(initial, other, staff, normal)
		again, fresh := signInBrowser(t, s, accountEmail, false)
		require.Equal(t, operator, again)
		currentSession(t, s, fresh, user.ID, 1)
		_, err = pool.ExecContext(ctx, `UPDATE users SET support_enabled=false,support_revision=support_revision+1,
			disabled_at=CURRENT_TIMESTAMP WHERE id=$1`, user.ID)
		require.NoError(t, err)
		stale(fresh)
		_, err = s.Login(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil), accountEmail, oldPassword)
		require.ErrorIs(t, err, ErrUnauthorized)
	})
}

func TestConcurrentSupportChangeAndLogin(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s := New(pool, true)
		user, _ := signInBrowser(t, s, accountEmail, true)
		for _, change := range []struct {
			enabled       bool
			before, after string
		}{{true, "user", "support"}, {false, "support", "user"}} {
			w := httptest.NewRecorder()
			var login User
			done := make(chan error, 1)
			go func() {
				var err error
				login, err = s.Login(w, httptest.NewRequest(http.MethodPost, "/", nil), accountEmail, oldPassword)
				done <- err
			}()
			setSupport(t, pool, user.ID, change.enabled)
			require.NoError(t, <-done)
			current, err := s.Current(browserCookie(t, s, w))
			if login.Role == change.before {
				// A session issued before the update must already be revoked.
				require.ErrorIs(t, err, ErrUnauthorized)
			} else {
				require.NoError(t, err)
				require.Equal(t, change.after, login.Role)
				require.Equal(t, login, current)
			}
		}
	})
}

func TestStaffLoginDuringSupportRevocation(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		user, staff, account, customerReq, staffReq := supportSessions(t, pool)
		w := httptest.NewRecorder()
		done := make(chan error, 1)
		go func() {
			_, err := staff.Login(w, httptest.NewRequest(http.MethodPost, "/", nil), account.Email, oldPassword)
			done <- err
		}()
		setSupport(t, pool, account.ID, false)
		loginErr := <-done
		// Neither the existing sessions nor a racing login may survive a
		// revoke and re-grant. A login after revocation cannot mint a cookie.
		setSupport(t, pool, account.ID, true)
		_, err := user.Current(customerReq)
		require.ErrorIs(t, err, ErrUnauthorized)
		_, err = staff.Current(staffReq)
		require.ErrorIs(t, err, ErrUnauthorized)
		if loginErr == nil {
			_, err = staff.Current(browserCookie(t, staff, w))
			require.ErrorIs(t, err, ErrUnauthorized)
		} else {
			require.ErrorIs(t, loginErr, ErrUnauthorized)
			require.True(t, w.Header().Get("Set-Cookie") == "")
		}
		_, newReq := signInBrowser(t, staff, account.Email, false)
		currentSession(t, staff, newReq, account.ID, 1)
	})
}
