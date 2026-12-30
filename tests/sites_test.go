// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/adapters/demopanel"
	"subkite.local/subscriptions/internal/auth"
	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/httpapi"
	"subkite.local/subscriptions/internal/testdb"
)

func serveTestSite(t *testing.T, handler http.Handler) string {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server.URL
}

// Each client is bound to one origin. The request path never chooses the server.
func shopOrigins(t *testing.T, pool *db.DB, orders *commerce.Service, key []byte) (user, admin string) {
	t.Helper()
	user = serveTestSite(t, httpapi.New(pool, auth.New(pool, false), orders, key))
	admin = serveTestSite(t, httpapi.NewAdmin(pool, auth.NewStaff(pool, false), orders, key))
	return user, admin
}

type shopFixture struct {
	admin, owner, guest *browser
	creds               contract.Credentials
	orders              *commerce.Service
}

// Share the same worker and database across the two independent HTTP sites.
func setupShop(t *testing.T, pool *db.DB) shopFixture {
	t.Helper()
	key, err := pool.AppSecret(t.Context())
	require.NoError(t, err)
	orders, err := commerce.New(pool, demopanel.Panel{Pool: pool}, key, true)
	require.NoError(t, err)
	startWorker(t, orders)
	userURL, adminURL := shopOrigins(t, pool, orders, key)
	admin, owner := newBrowser(t, adminURL), newBrowser(t, userURL)
	admin.request(t, "POST", "/api/setup", contract.SetupRequest{
		Email: "operator@example.test", Password: rand.Text(),
	}, 200)
	return shopFixture{admin, owner, newBrowser(t, userURL), register(t, owner), orders}
}

func (f shopFixture) purchase(t *testing.T) contract.Order {
	t.Helper()
	return fetch[contract.Order](t, f.owner, "POST", "/api/orders", contract.Purchase{
		PlanID: "duo", Kind: "purchase", RequestID: rand.Text(),
	})
}

func userOrigin(t *testing.T, pool *db.DB) string {
	t.Helper()
	key, err := pool.AppSecret(t.Context())
	require.NoError(t, err)
	return serveTestSite(t, httpapi.New(pool, auth.New(pool, false), nil, key))
}

func supportBrowser(t *testing.T, admin *browser, userURL string) *browser {
	t.Helper()
	candidate := newBrowser(t, userURL)
	creds := register(t, candidate)
	id := fetch[contract.User](t, candidate, "GET", "/api/me", nil).ID
	admin.request(t, "POST", "/api/admin/users/"+id+"/support", supportChange(true, 1, "安排客服"), 200)
	return supportLogin(t, admin.origin, creds, id, "support")
}

func namedSession(t *testing.T, b *browser, name string) string {
	t.Helper()
	u, err := url.Parse(b.origin)
	require.NoError(t, err)
	for _, cookie := range b.client.Jar.Cookies(u) {
		if cookie.Name == name {
			return cookie.Value
		}
	}
	return ""
}

func TestSeparateSitesSetupAndLogout(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		key, err := pool.AppSecret(t.Context())
		require.NoError(t, err)
		userURL, adminURL := shopOrigins(t, pool, nil, key)
		require.NotEqual(t, userURL, adminURL)
		user, admin := newBrowser(t, userURL), newBrowser(t, adminURL)
		// Browser cookies are shared between ports on the same host.
		admin.client.Jar = user.client.Jar
		checkIsolation := func() {
			t.Helper()
			for _, tc := range []struct {
				site  *browser
				paths []string
			}{
				{user, []string{"/api/setup", "/api/admin/settings", "/api/admin/orders", "/api/admin/tickets"}},
				{admin, []string{"/api/auth/register", "/api/plans", "/api/orders", "/api/subscriptions",
					"/api/tickets", "/api/notifications", "/api/demo/receipt", "/sub/example"}},
			} {
				for _, path := range tc.paths {
					for _, method := range []string{"GET", "POST", "DELETE"} {
						tc.site.request(t, method, path, nil, 404)
					}
				}
			}
		}
		checkIsolation()
		for _, client := range []*browser{user, admin} {
			client.request(t, "GET", "/healthz", nil, 200)
			site := fetch[contract.SiteSettings](t, client, "GET", "/api/site", nil)
			require.True(t, site.Initialized != nil && !*site.Initialized)
		}
		credentials := contract.Credentials{Email: "installer@example.test", Password: rand.Text()}
		user.request(t, "POST", "/api/setup", credentials, 404)
		require.False(t, fetch[contract.SetupStatus](t, admin, "GET", "/api/setup", nil).Initialized)
		operator := fetch[contract.User](t, admin, "POST", "/api/setup", credentials)
		require.Equal(t, "admin", operator.Role)
		ready := fetch[contract.SiteSettings](t, user, "GET", "/api/site", nil)
		require.True(t, ready.Initialized == nil || *ready.Initialized)
		require.Equal(t, ready, fetch[contract.SiteSettings](t, admin, "GET", "/api/site", nil))
		staffToken := namedSession(t, user, "subkite_admin_session")
		require.True(t, staffToken != "" && namedSession(t, user, "subkite_session") == "")
		user.request(t, "GET", "/api/me", nil, 401)
		user.request(t, "POST", "/api/auth/login", credentials, 401)
		account := register(t, user)
		userToken := namedSession(t, admin, "subkite_session")
		require.True(t, userToken != "" && staffToken != userToken)
		admin.request(t, "POST", "/api/auth/login", account, 401)
		require.True(t, operator == fetch[contract.User](t, admin, "GET", "/api/me", nil))
		admin.request(t, "GET", "/api/admin/users", nil, 200)
		checkIsolation()

		admin.request(t, "POST", "/api/auth/logout", nil, 200)
		admin.request(t, "GET", "/api/me", nil, 401)
		require.True(t, namedSession(t, user, "subkite_session") == userToken)
		require.True(t, fetch[contract.User](t, user, "GET", "/api/me", nil).Email == account.Email)
		admin.request(t, "POST", "/api/auth/login", credentials, 200)
		user.request(t, "POST", "/api/auth/logout", nil, 200)
		user.request(t, "GET", "/api/me", nil, 401)
		require.True(t, operator == fetch[contract.User](t, admin, "GET", "/api/me", nil))
	})
}

func TestSupportSessionIsolationAcrossSites(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		applicant := newBrowser(t, userOrigin(t, pool))
		creds := register(t, applicant)
		id := fetch[contract.User](t, applicant, "GET", "/api/me", nil).ID
		admin.request(t, "POST", "/api/admin/users/"+id+"/support", supportChange(true, 1, "安排客服"), 200)
		user := supportLogin(t, applicant.origin, creds, id, "support")
		staff := supportLogin(t, admin.origin, creds, id, "support")
		frontID := accountSessions(t, user, 1)[0].ID
		staffID := accountSessions(t, staff, 1)[0].ID
		require.NotEqual(t, frontID, staffID)
		user.request(t, "POST", sessionsPath+"/"+staffID+"/revoke", nil, 404)
		staff.request(t, "POST", sessionsPath+"/"+frontID+"/revoke", nil, 404)

		// This account is allowed on both sites. Even renaming a valid
		// cookie must not move its session to the other listener.
		for _, tc := range []struct {
			from, to *browser
			name     string
		}{{user, staff, "subkite_admin_session"}, {staff, user, "subkite_session"}} {
			probe := newBrowser(t, tc.to.origin)
			u, err := url.Parse(probe.origin)
			require.NoError(t, err)
			probe.client.Jar.SetCookies(u, []*http.Cookie{{Name: tc.name, Value: sessionToken(t, tc.from), Path: "/"}})
			probe.request(t, "GET", "/api/me", nil, 401)
			probe.request(t, "GET", sessionsPath, nil, 401)
			probe.request(t, "POST", "/api/auth/logout", nil, 401)
			tc.from.request(t, "GET", "/api/me", nil, 200)
		}
		second := signedInBrowser(t, user.origin, creds)
		require.Zero(t, fetch[contract.SessionsRevoked](t, staff, "POST", sessionsPath+"/revoke-others", nil).Revoked)
		accountSessions(t, user, 2)
		second.request(t, "GET", "/api/me", nil, 200)
		// A password change is account-wide, unlike per-site session controls.
		next := rand.Text()
		staff.request(t, "POST", passwordPath, passwordChange(creds.Password, next), 200)
		require.NotEqual(t, staffID, accountSessions(t, staff, 1)[0].ID)
		staff.request(t, "GET", adminTicketsPath, nil, 200)
		for _, old := range []*browser{user, second} {
			old.request(t, "GET", "/api/me", nil, 401)
		}
		user.request(t, "POST", "/api/auth/login", creds, 401)
		creds.Password = next
		user.request(t, "POST", "/api/auth/login", creds, 200)
		user.request(t, "GET", ticketsPath, nil, 200)
		user.request(t, "GET", adminTicketsPath, nil, 404)
	})
}
