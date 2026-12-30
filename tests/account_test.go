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
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/auth"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/testdb"
)

const (
	sessionsPath = "/api/me/sessions"
	passwordPath = "/api/me/password"
)

func passwordChange(current, next string) map[string]string {
	return map[string]string{"currentPassword": current, "newPassword": next}
}

func sessionToken(t *testing.T, b *browser) string {
	t.Helper()
	origin, err := url.Parse(b.origin)
	require.NoError(t, err)
	for _, c := range b.client.Jar.Cookies(origin) {
		if (c.Name == auth.CookieName || c.Name == auth.StaffCookieName) && c.Value != "" {
			return c.Value
		}
	}
	t.Fatal("session cookie missing")
	return ""
}

func accountSessions(t *testing.T, b *browser, count int) []contract.BrowserSession {
	t.Helper()
	data := b.request(t, "GET", sessionsPath, nil, 200)
	require.False(t, bytes.Contains(data, []byte(sessionToken(t, b))), "session cookie exposed")
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var sessions []contract.BrowserSession
	require.True(t, decoder.Decode(&sessions) == nil, "unexpected fields in session list")
	require.Equal(t, count, len(sessions))
	publicID := regexp.MustCompile("^[0-9a-f]{32}$")
	seen := map[string]bool{}
	for i, s := range sessions {
		require.True(t, publicID.MatchString(s.ID) && !seen[s.ID], "invalid or duplicate public session ID")
		seen[s.ID] = true
		require.Equal(t, i == 0, s.Current)
		require.NotEmpty(t, s.Device)
		created, err := time.Parse(time.RFC3339Nano, s.CreatedAt)
		require.NoError(t, err)
		expires, err := time.Parse(time.RFC3339Nano, s.ExpiresAt)
		require.NoError(t, err)
		require.True(t, expires.After(created))
	}
	return sessions
}

func signedInBrowser(t *testing.T, origin string, creds contract.Credentials) *browser {
	t.Helper()
	b := newBrowser(t, origin)
	b.request(t, "POST", "/api/auth/login", creds, 200)
	return b
}

// Preserve the loopback-only transport while exercising a browser user agent
// with an identifying suffix that must never reach the account screen.
type accountDevice struct{ *http.Transport }

func (d accountDevice) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0) Chrome/123.0.0.0 private-device-marker")
	return d.Transport.RoundTrip(req)
}

func TestAccountSessionsAndRevocation(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		owner := newBrowser(t, userOrigin(t, pool))
		guest := newBrowser(t, owner.origin)
		owner.client.Transport = accountDevice{owner.client.Transport.(*http.Transport)}
		creds := register(t, owner)
		current := accountSessions(t, owner, 1)[0]
		require.True(t, strings.Contains(current.Device, "Windows") && strings.Contains(current.Device, "Chrome"))
		require.False(t, strings.Contains(current.Device, "private-device-marker") || strings.Contains(current.Device, "123.0"))
		var device string
		require.NoError(t, pool.QueryRowContext(t.Context(), "SELECT device FROM auth_sessions WHERE public_id=$1", current.ID).Scan(&device))
		require.True(t, device == current.Device, "stored device must also be a summary")
		revoke := func(id string) string { return sessionsPath + "/" + id + "/revoke" }
		others := sessionsPath + "/revoke-others"
		guest.request(t, "GET", sessionsPath, nil, 401)
		guest.request(t, "POST", revoke(current.ID), nil, 401)
		guest.request(t, "POST", others, nil, 401)
		guest.request(t, "POST", passwordPath, passwordChange(creds.Password, rand.Text()), 401)
		owner.request(t, "POST", revoke(current.ID), nil, 400)
		owner.request(t, "POST", revoke(strings.Repeat("f", 32)), nil, 404)
		foreign := accountSessions(t, admin, 1)[0]
		owner.request(t, "POST", revoke(foreign.ID), nil, 404)
		admin.request(t, "POST", revoke(current.ID), nil, 404)

		target := signedInBrowser(t, owner.origin, creds)
		targetID := accountSessions(t, target, 2)[0].ID
		expired := signedInBrowser(t, owner.origin, creds)
		expiredID := accountSessions(t, expired, 3)[0].ID
		first := signedInBrowser(t, owner.origin, creds)
		second := signedInBrowser(t, owner.origin, creds)
		require.True(t, accountSessions(t, owner, 5)[0] == current)
		// Expire an existing session without another login purging it.
		past := time.Now().UTC().Add(-time.Hour)
		_, err := pool.ExecContext(t.Context(), "UPDATE auth_sessions SET created_at=$1, expires_at=$2 WHERE public_id=$3",
			past.Add(-time.Hour), past, expiredID)
		require.NoError(t, err)
		expired.request(t, "GET", sessionsPath, nil, 401)
		owner.request(t, "POST", revoke(expiredID), nil, 404)
		for _, s := range accountSessions(t, owner, 4) {
			require.True(t, s.ID != expiredID && s.ID != foreign.ID)
		}
		one := fetch[contract.SessionsRevoked](t, owner, "POST", revoke(targetID), nil)
		require.EqualValues(t, 1, one.Revoked)
		target.request(t, "GET", "/api/me", nil, 401)
		owner.request(t, "POST", revoke(targetID), nil, 404)
		first.request(t, "GET", "/api/me", nil, 200)
		second.request(t, "GET", "/api/me", nil, 200)
		require.EqualValues(t, 2, fetch[contract.SessionsRevoked](t, owner, "POST", others, nil).Revoked)
		require.Zero(t, fetch[contract.SessionsRevoked](t, owner, "POST", others, nil).Revoked)
		first.request(t, "GET", "/api/me", nil, 401)
		second.request(t, "GET", "/api/me", nil, 401)
		require.True(t, accountSessions(t, owner, 1)[0] == current)
		require.True(t, accountSessions(t, admin, 1)[0] == foreign)
	})
}

func TestAccountPasswordRotation(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		owner := newBrowser(t, userOrigin(t, pool))
		creds := register(t, owner)
		other := signedInBrowser(t, owner.origin, creds)
		before := accountSessions(t, owner, 2)
		oldToken := sessionToken(t, owner)
		// Keep a copy of the browser state before rotation. Checking the new
		// cookie alone would miss an old session still accepted by the server.
		stale := newBrowser(t, owner.origin)
		origin, err := url.Parse(owner.origin)
		require.NoError(t, err)
		stale.client.Jar.SetCookies(origin, owner.client.Jar.Cookies(origin))
		stale.request(t, "GET", "/api/me", nil, 200)

		next := strings.Repeat("密", 24)
		for _, malformed := range []map[string]any{
			{"newPassword": next}, {"currentPassword": creds.Password},
			{"currentPassword": nil, "newPassword": next}, {"currentPassword": creds.Password, "newPassword": nil},
			{"currentPassword": "", "newPassword": next},
		} {
			owner.request(t, "POST", passwordPath, malformed, 400)
		}
		for _, invalid := range []string{"", "1234567", strings.Repeat("密", 7), next + "x", creds.Password} {
			owner.request(t, "POST", passwordPath, passwordChange(creds.Password, invalid), 400)
		}
		owner.request(t, "POST", passwordPath, passwordChange(rand.Text(), next), 403)
		change := passwordChange(creds.Password, next)
		change["userId"] = fetch[contract.User](t, admin, "GET", "/api/me", nil).ID
		owner.request(t, "POST", passwordPath, change, 400)
		delete(change, "userId")
		require.True(t, sessionToken(t, owner) == oldToken)
		checkUnread(t, owner, 0)

		data := owner.request(t, "POST", passwordPath, change, 200)
		fresh := sessionToken(t, owner)
		require.True(t, fresh != oldToken, "current browser cookie did not rotate")
		after := accountSessions(t, owner, 1)[0]
		for _, s := range before {
			require.True(t, after.ID != s.ID)
		}
		stale.request(t, "GET", "/api/me", nil, 401)
		other.request(t, "GET", "/api/me", nil, 401)
		other.request(t, "POST", "/api/auth/login", creds, 401)
		other.request(t, "POST", "/api/auth/login", contract.Credentials{Email: creds.Email, Password: next}, 200)
		checkAdminInboxEmpty(t, pool, admin)
		feed := owner.request(t, "GET", notificationsPath, nil, 200)
		audit := admin.request(t, "GET", "/api/admin/audit", nil, 200)
		for _, response := range [][]byte{data, feed, audit, owner.request(t, "GET", sessionsPath, nil, 200)} {
			for _, secret := range []string{creds.Password, next, oldToken, fresh, "token_hash", "password_hash", "$2a$"} {
				require.False(t, bytes.Contains(response, []byte(secret)), "private account data exposed")
			}
		}
		var message contract.Message
		require.NoError(t, json.Unmarshal(data, &message))
		require.NotEmpty(t, message.Message)
		var page contract.NotificationPage
		require.NoError(t, json.Unmarshal(feed, &page))
		require.Equal(t, 1, page.UnreadCount)
		require.Len(t, page.Items, 1)
		require.Equal(t, "account.password", page.Items[0].Kind)
		require.True(t, bytes.Contains(audit, []byte("account.password")))
	})
}

// Both operations invalidate the other browser. Once the requests finish,
// the only remaining session must belong to the successful caller.
func raceAccountRequests(t *testing.T, clients [2]*browser, submit func(*testing.T, int) []byte) int {
	t.Helper()
	winners := make(chan int, 2)
	t.Run("concurrent requests", func(t *testing.T) {
		for i, name := range []string{"first", "second"} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				var problem contract.Error
				require.NoError(t, json.Unmarshal(submit(t, i), &problem))
				if problem.Code == "" {
					winners <- i
				}
			})
		}
	})
	require.Len(t, winners, 1)
	winner := <-winners
	accountSessions(t, clients[winner], 1)
	clients[1-winner].request(t, "GET", "/api/me", nil, 401)
	return winner
}

func TestAccountConcurrentPasswordChanges(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		settingsAdmin(t, pool)
		first := newBrowser(t, userOrigin(t, pool))
		creds := register(t, first)
		clients := [2]*browser{first, signedInBrowser(t, first.origin, creds)}
		passwords := []string{rand.Text(), rand.Text()}
		winner := raceAccountRequests(t, clients, func(t *testing.T, i int) []byte {
			body := passwordChange(creds.Password, passwords[i])
			return clients[i].request(t, "POST", passwordPath, body, 200, 401)
		})
		loser := 1 - winner
		checkUnread(t, clients[winner], 1)
		for _, password := range []string{creds.Password, passwords[loser]} {
			clients[loser].request(t, "POST", "/api/auth/login", contract.Credentials{Email: creds.Email, Password: password}, 401)
		}
		signedInBrowser(t, first.origin, contract.Credentials{Email: creds.Email, Password: passwords[winner]})
	})
}

func TestAccountConcurrentRevocation(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		settingsAdmin(t, pool)
		first := newBrowser(t, userOrigin(t, pool))
		creds := register(t, first)
		clients := [2]*browser{first, signedInBrowser(t, first.origin, creds)}
		// A request authenticated before another browser signs it out must
		// recheck its own session before deleting the other browser's session.
		raceAccountRequests(t, clients, func(t *testing.T, i int) []byte {
			return clients[i].request(t, "POST", sessionsPath+"/revoke-others", nil, 200, 401)
		})
	})
}

func TestAccountAuditFailureRollsBack(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		settingsAdmin(t, pool)
		owner := newBrowser(t, userOrigin(t, pool))
		creds := register(t, owner)
		other := signedInBrowser(t, owner.origin, creds)
		before := accountSessions(t, owner, 2)
		token := sessionToken(t, owner)
		next := rand.Text()
		_, err := pool.ExecContext(t.Context(), "ALTER TABLE audit_log RENAME TO unavailable_audit_log")
		require.NoError(t, err)
		owner.request(t, "POST", sessionsPath+"/"+before[1].ID+"/revoke", nil, 500)
		owner.request(t, "POST", sessionsPath+"/revoke-others", nil, 500)
		owner.request(t, "POST", passwordPath, passwordChange(creds.Password, next), 500)
		require.True(t, sessionToken(t, owner) == token, "cookie changed before commit")
		after := accountSessions(t, owner, 2)
		require.True(t, before[0] == after[0] && before[1] == after[1], "original sessions were changed")
		other.request(t, "GET", "/api/me", nil, 200)
		checkUnread(t, owner, 0)
		probe := newBrowser(t, owner.origin)
		probe.request(t, "POST", "/api/auth/login", contract.Credentials{Email: creds.Email, Password: next}, 401)
		probe.request(t, "POST", "/api/auth/login", creds, 200)
	})
}
