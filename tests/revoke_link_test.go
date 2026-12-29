// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"crypto/rand"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/testdb"
)

func linkChange(password, revision string) map[string]string {
	return map[string]string{"password": password, "linkRevision": revision}
}

func TestRevokeLinkAccessAndValidation(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupUsage(t, pool)
		guest, other := newBrowser(t, f.owner.origin), newBrowser(t, f.owner.origin)
		otherCreds := register(t, other)
		path := "/api/subscriptions/" + f.sub.ID + "/link"
		revoke := path + "/revoke"
		require.Equal(t, "0", f.sub.LinkRevision)
		// Existing clients omit the revision when issuing a download link.
		link := issue(t, f.owner, f.sub.ID, f.creds.Password)
		current := onlySubscription(t, f.owner)
		require.True(t, current.HasLink)
		require.Equal(t, "1", current.LinkRevision)
		valid := linkChange(f.creds.Password, current.LinkRevision)
		guest.request(t, "POST", revoke, valid, 401)
		other.request(t, "POST", revoke, linkChange(otherCreds.Password, current.LinkRevision), 404)
		f.owner.request(t, "POST", "/api/subscriptions/"+uuid.NewString()+"/link/revoke", valid, 404)
		wrong := rand.Text()
		f.owner.request(t, "POST", path, map[string]string{"password": wrong}, 401)
		data := f.owner.request(t, "POST", revoke, linkChange(wrong, current.LinkRevision), 401)
		require.Equal(t, "wrong_password", ticketResponse[contract.Error](t, data, wrong, f.creds.Password).Code)
		f.owner.request(t, "POST", revoke, map[string]string{"password": f.creds.Password}, 400)
		for _, invalid := range []string{"0", "-1", "1.5", "9223372036854775808"} {
			f.owner.request(t, "POST", revoke, linkChange(f.creds.Password, invalid), 400)
		}
		require.Equal(t, current, onlySubscription(t, f.owner))
		guest.request(t, "GET", link, nil, 200)
		checkUnread(t, f.owner, 3)
	})
}

func TestRevokeLinkRetryAndReissue(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupUsage(t, pool)
		guest := newBrowser(t, f.owner.origin)
		path := "/api/subscriptions/" + f.sub.ID + "/link"
		adminPath := "/api/admin/subscriptions/" + f.sub.ID
		private := []string{f.creds.Password, sessionToken(t, f.owner), "/sub/"}
		issueAt := func(revision string) string {
			t.Helper()
			body := linkChange(f.creds.Password, revision)
			link := fetch[contract.DownloadLink](t, f.owner, "POST", path, body)
			u, err := url.Parse(link.URL)
			require.True(t, err == nil && strings.HasPrefix(u.Path, "/sub/") && len(u.Path) > len("/sub/"), "invalid download path")
			private = append(private, strings.TrimPrefix(u.Path, "/sub/"))
			return u.RequestURI()
		}
		revoke := func(revision string) {
			t.Helper()
			raw := f.owner.request(t, "POST", path+"/revoke", linkChange(f.creds.Password, revision), 200)
			require.NotEmpty(t, ticketResponse[contract.Message](t, raw, private...).Message)
			sub := onlySubscription(t, f.owner)
			require.False(t, sub.HasLink)
			require.Equal(t, revision, sub.LinkRevision)
		}
		first := issueAt("0")
		guest.request(t, "GET", first, nil, 200)
		revoke("1")
		revoke("1")
		guest.request(t, "GET", first, nil, 404)
		checkUnread(t, f.owner, 4)
		current := issueAt("1")
		for _, endpoint := range []string{path, path + "/revoke"} {
			raw := f.owner.request(t, "POST", endpoint, linkChange(f.creds.Password, "1"), 409)
			require.Equal(t, "link_conflict", ticketResponse[contract.Error](t, raw, private...).Code)
		}
		guest.request(t, "GET", first, nil, 404)
		guest.request(t, "GET", current, nil, 200)
		for _, raw := range [][]byte{
			f.owner.request(t, "GET", "/api/subscriptions", nil, 200),
			f.admin.request(t, "GET", "/api/admin/subscriptions", nil, 200),
		} {
			list := ticketResponse[[]contract.Subscription](t, raw, private...)
			require.Len(t, list, 1)
			require.True(t, list[0].HasLink)
			require.Equal(t, "2", list[0].LinkRevision)
		}

		// Resuming a paused subscription cannot revive a revoked credential.
		reason := contract.Reason{Reason: "暂停期间撤销地址"}
		f.admin.request(t, "POST", adminPath+"/pause", reason, 200)
		revoke("2")
		f.admin.request(t, "POST", adminPath+"/resume", reason, 200)
		guest.request(t, "GET", current, nil, 404)
		feed := ticketResponse[contract.NotificationPage](t, f.owner.request(t, "GET", notificationsPath, nil, 200), private...)
		var revoked int
		for _, item := range feed.Items {
			if item.Kind == "subscription.link_revoked" {
				require.Equal(t, f.sub.ID, item.ResourceID)
				require.Equal(t, f.sub.PlanName, item.Label)
				revoked++
			}
		}
		require.Equal(t, 2, revoked)
		audit := ticketResponse[[]contract.AuditEntry](t, f.admin.request(t, "GET", "/api/admin/audit", nil, 200), private...)
		var logged int
		for _, entry := range audit {
			if entry.Action == "subscription.link_revoked" {
				require.True(t, entry.Subject == f.sub.ID && entry.Actor == f.creds.Email)
				logged++
			}
		}
		require.Equal(t, 2, logged)
	})
}
