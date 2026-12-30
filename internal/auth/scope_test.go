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
	"testing"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/testdb"
)

func TestSessionScopeSetupAndRoles(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		user, staff := New(pool, true), NewStaff(pool, true)
		require.False(t, user.IsStaff())
		require.True(t, staff.IsStaff())
		require.Equal(t, "subkite_session", user.CookieName())
		require.Equal(t, "subkite_admin_session", staff.CookieName())

		const adminEmail = "admin@example.test"
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		w := httptest.NewRecorder()
		_, err := user.Setup(w, r, adminEmail, oldPassword, "", "")
		require.ErrorIs(t, err, ErrUnauthorized)
		_, err = staff.Register(w, r, accountEmail, oldPassword)
		require.ErrorIs(t, err, ErrUnauthorized)
		require.True(t, w.Header().Get("Set-Cookie") == "")
		ready, err := staff.Initialized(ctx)
		require.NoError(t, err)
		require.False(t, ready)

		admin, err := staff.Setup(w, r, adminEmail, oldPassword, "", "")
		require.NoError(t, err)
		require.Equal(t, "admin", admin.Role)
		adminReq := browserCookie(t, staff, w)
		got, err := staff.Current(adminReq)
		require.NoError(t, err)
		require.Equal(t, admin, got)
		ready, err = user.Initialized(ctx)
		require.NoError(t, err)
		require.True(t, ready)
		_, err = staff.Setup(httptest.NewRecorder(), r, "another@example.test", oldPassword, "", "")
		require.ErrorIs(t, err, ErrSetupComplete)

		ordinary, customerReq := signInBrowser(t, user, accountEmail, true)
		for _, tc := range []struct {
			service *Service
			denied  User
			current *http.Request
			want    User
		}{{user, admin, customerReq, ordinary}, {staff, ordinary, adminReq, admin}} {
			w := httptest.NewRecorder()
			_, err := tc.service.Login(w, tc.current, tc.denied.Email, oldPassword)
			require.ErrorIs(t, err, ErrUnauthorized)
			require.True(t, w.Header().Get("Set-Cookie") == "")
			require.ErrorIs(t, tc.service.CheckPassword(ctx, tc.denied.ID, oldPassword), ErrUnauthorized)
			// A refused login must leave this browser's existing session intact.
			current, err := tc.service.Current(tc.current)
			require.NoError(t, err)
			require.Equal(t, tc.want, current)
		}
		var users, sessions int
		require.NoError(t, pool.QueryRowContext(ctx,
			"SELECT (SELECT COUNT(*) FROM users), (SELECT COUNT(*) FROM auth_sessions)").Scan(&users, &sessions))
		require.Equal(t, 2, users)
		require.Equal(t, 2, sessions)
	})
}

func supportSessions(t *testing.T, pool *db.DB) (*Service, *Service, User, *http.Request, *http.Request) {
	t.Helper()
	user, staff := New(pool, true), NewStaff(pool, true)
	account, _ := signInBrowser(t, user, accountEmail, true)
	setSupport(t, pool, account.ID, true)
	account, customerReq := signInBrowser(t, user, accountEmail, false)
	operator, operatorReq := signInBrowser(t, staff, accountEmail, false)
	require.Equal(t, "support", account.Role)
	require.Equal(t, account, operator)
	return user, staff, account, customerReq, operatorReq
}

func TestSessionScopeManagement(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		user, staff, account, first, second := supportSessions(t, pool)
		_, customerDevice := signInBrowser(t, user, accountEmail, false)
		_, staffDevice := signInBrowser(t, staff, accountEmail, false)
		// Cookies are shared by ports on a host. A browser can send both.
		both := first.Clone(t.Context())
		cookie, err := second.Cookie(StaffCookieName)
		require.NoError(t, err)
		both.AddCookie(cookie)
		customerID := currentSession(t, user, both, account.ID, 2).ID
		staffID := currentSession(t, staff, both, account.ID, 2).ID
		require.True(t, customerID != staffID)
		_, err = user.RevokeSession(both, account.ID, staffID)
		require.ErrorIs(t, err, sql.ErrNoRows)
		_, err = staff.RevokeSession(both, account.ID, customerID)
		require.ErrorIs(t, err, sql.ErrNoRows)
		n, err := user.RevokeSession(both, account.ID, "")
		require.NoError(t, err)
		require.Equal(t, int64(1), n)
		_, err = user.Current(customerDevice)
		require.ErrorIs(t, err, ErrUnauthorized)
		target := currentSession(t, staff, staffDevice, account.ID, 2)
		n, err = staff.RevokeSession(both, account.ID, target.ID)
		require.NoError(t, err)
		require.Equal(t, int64(1), n)
		currentSession(t, user, both, account.ID, 1)

		w := httptest.NewRecorder()
		_, err = staff.Login(w, both, account.Email, oldPassword)
		require.NoError(t, err)
		replacement := browserCookie(t, staff, w)
		_, err = staff.Current(both)
		require.ErrorIs(t, err, ErrUnauthorized)
		currentSession(t, user, both, account.ID, 1)
		w = httptest.NewRecorder()
		require.NoError(t, user.Logout(w, both))
		cookies := w.Result().Cookies()
		require.True(t, len(cookies) == 1 && cookies[0].Name == CookieName && cookies[0].MaxAge < 0)
		_, err = user.Current(both)
		require.ErrorIs(t, err, ErrUnauthorized)
		currentSession(t, staff, replacement, account.ID, 1)
	})
}

func TestRenamedCookieCannotCrossScopes(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		user, staff, account, first, second := supportSessions(t, pool)
		for _, tc := range []struct {
			from, to *Service
			original *http.Request
		}{{user, staff, first}, {staff, user, second}} {
			_, err := tc.to.Current(tc.original)
			require.ErrorIs(t, err, ErrUnauthorized)
			cookie, err := tc.original.Cookie(tc.from.CookieName())
			require.NoError(t, err)
			cookie.Name = tc.to.CookieName()
			renamed := httptest.NewRequest(http.MethodPost, "/", nil)
			renamed.AddCookie(cookie)
			_, err = tc.to.Current(renamed)
			require.ErrorIs(t, err, ErrUnauthorized)
			_, err = tc.to.Sessions(renamed, account.ID)
			require.ErrorIs(t, err, ErrUnauthorized)
			_, err = tc.to.RevokeSession(renamed, account.ID, "")
			require.ErrorIs(t, err, ErrUnauthorized)
			w := httptest.NewRecorder()
			require.ErrorIs(t, tc.to.ChangePassword(w, renamed, account.ID, oldPassword, newPassword), ErrUnauthorized)
			require.True(t, w.Header().Get("Set-Cookie") == "")
			require.NoError(t, tc.to.Logout(w, renamed))
			cookies := w.Result().Cookies()
			require.True(t, len(cookies) == 1 && cookies[0].Name == tc.to.CookieName() && cookies[0].MaxAge < 0)
			_, err = tc.to.Login(httptest.NewRecorder(), renamed, accountEmail, oldPassword)
			require.NoError(t, err)
			current, err := tc.from.Current(tc.original)
			require.NoError(t, err)
			require.Equal(t, account, current)
		}
	})
}

func TestPasswordChangeRevokesBothScopes(t *testing.T) {
	for _, origin := range []string{userScope, staffScope} {
		t.Run(origin, func(t *testing.T) {
			testdb.Each(t, func(t *testing.T, pool *db.DB) {
				user, staff, account, first, second := supportSessions(t, pool)
				service, caller := user, first
				if origin == staffScope {
					service, caller = staff, second
				}
				w := httptest.NewRecorder()
				require.NoError(t, service.ChangePassword(w, caller, account.ID, oldPassword, newPassword))
				_, err := user.Current(first)
				require.ErrorIs(t, err, ErrUnauthorized)
				_, err = staff.Current(second)
				require.ErrorIs(t, err, ErrUnauthorized)
				currentSession(t, service, browserCookie(t, service, w), account.ID, 1)
				var remaining int
				require.NoError(t, pool.QueryRowContext(t.Context(),
					"SELECT COUNT(*) FROM auth_sessions WHERE user_id=$1", account.ID).Scan(&remaining))
				require.Equal(t, 1, remaining)
			})
		})
	}
}
