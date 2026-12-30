// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"crypto/rand"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/testdb"
)

const auditSearchPath = "/api/admin/audit/search"

func searchAudit(t *testing.T, admin *browser, input map[string]string) contract.AuditPage {
	t.Helper()
	raw := admin.request(t, "POST", auditSearchPath, input, 200)
	page := settingsResponse[contract.AuditPage](t, raw)
	require.NotNil(t, page.Items)
	return page
}

func insertAuditEntry(t *testing.T, pool *db.DB, actor contract.User, action, subject, detail string, at time.Time) contract.AuditEntry {
	t.Helper()
	var id int64
	var actorID any
	if actor.ID != "" {
		actorID = actor.ID
	}
	err := pool.QueryRowContext(t.Context(), `INSERT INTO audit_log(actor_id,action,subject,detail,created_at)
		VALUES($1,$2,$3,$4,$5) RETURNING id`, actorID, action, subject, detail, at).Scan(&id)
	require.NoError(t, err)
	return contract.AuditEntry{
		ID: strconv.FormatInt(id, 10), Actor: actor.Email, Action: action, Subject: subject, Detail: detail,
		CreatedAt: at.UTC().Format(time.RFC3339Nano),
	}
}

func TestAuditSearchAccessAndValidation(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		guest, user := newBrowser(t, admin.origin), newBrowser(t, userOrigin(t, pool))
		creds := register(t, user)
		id := fetch[contract.User](t, user, "GET", "/api/me", nil).ID
		guest.request(t, "POST", auditSearchPath, map[string]string{}, 401)
		user.request(t, "POST", auditSearchPath, map[string]string{}, 404)
		admin.request(t, "POST", "/api/admin/users/"+id+"/support", supportChange(true, 1, "客服轮值"), 200)
		support := supportLogin(t, admin.origin, creds, id, "support")
		support.request(t, "POST", auditSearchPath, map[string]string{}, 403)
		support.request(t, "GET", "/api/admin/audit", nil, 403)

		latest := func() []contract.AuditEntry {
			t.Helper()
			return fetch[[]contract.AuditEntry](t, admin, "GET", "/api/admin/audit", nil)
		}
		before := latest()
		for _, input := range []map[string]string{{}, {"query": ""}, {"query": "   "}} {
			require.Equal(t, contract.AuditPage{Items: before}, searchAudit(t, admin, input))
		}
		for key, invalid := range map[string][]string{
			"query":   {strings.Repeat("字", 129), "a\nb", "a\x00b"},
			"action":  {"", "order", "Order.created", "order.1a", "a.b.c", "a-b.c", strings.Repeat("a", 63) + ".b"},
			"subject": {"", "  ", strings.Repeat("字", 129)},
			"before":  {"", "0", "-1", "bad", "9223372036854775808"},
			"from":    {"", "2026-01-01"},
			"until":   {"", "2026-01-01T00:00:00"},
		} {
			for _, value := range invalid {
				admin.request(t, "POST", auditSearchPath, map[string]string{key: value}, 400)
			}
		}
		for _, until := range []string{"2026-01-01T00:00:00Z", "2026-01-01T07:59:59+08:00"} {
			admin.request(t, "POST", auditSearchPath, map[string]string{"from": "2026-01-01T00:00:00Z", "until": until}, 400)
		}
		searchAudit(t, admin, map[string]string{
			"query": " " + strings.Repeat("字", 128) + " ", "subject": strings.Repeat("字", 128),
			"action": strings.Repeat("a", 62) + ".b",
		})
		// Neither the search nor its private query text should enter the log.
		private := "lookup-" + rand.Text()
		require.Empty(t, searchAudit(t, admin, map[string]string{"query": private}).Items)
		require.Equal(t, before, latest())
	})
}

func TestAuditSearchFilters(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		operator := fetch[contract.User](t, admin, "GET", "/api/me", nil)
		system := contract.User{}
		from := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
		until := from.Add(time.Hour)
		const subject = "Batch-AbC"
		early := insertAuditEntry(t, pool, system, "order.created", subject, "Needle", from.Add(-time.Second))
		match := insertAuditEntry(t, pool, operator, "order.created", subject, "备注 Need%_le Needle", from)
		other := insertAuditEntry(t, pool, system, "order.created", subject+"-2", "NeedXXle Needle", from.Add(time.Minute))
		cancel := insertAuditEntry(t, pool, system, "order.cancelled", subject, "Needle", from.Add(2*time.Minute))
		note := insertAuditEntry(t, pool, system, "order.created", subject, "other", from.Add(3*time.Minute))
		late := insertAuditEntry(t, pool, system, "order.created", subject, "Needle", until)
		check := func(input map[string]string, want ...contract.AuditEntry) {
			t.Helper()
			require.Equal(t, contract.AuditPage{Items: want}, searchAudit(t, admin, input))
		}
		check(map[string]string{"query": "  NeEd%_LE  "}, match)
		check(map[string]string{"query": "_", "action": "order.created"}, match)
		check(map[string]string{"query": "ER.Canc"}, cancel)
		check(map[string]string{"query": "tCH-aB"}, late, note, cancel, other, match, early)
		check(map[string]string{"action": "order.created", "query": "MIN@EX"}, match)
		check(map[string]string{"subject": "  " + subject + "  "}, late, note, cancel, match, early)
		check(map[string]string{"subject": subject, "until": from.Format(time.RFC3339)}, early)
		check(map[string]string{"subject": subject, "from": until.Format(time.RFC3339)}, late)
		check(map[string]string{
			"from": from.In(time.FixedZone("offset", 8*3600)).Format(time.RFC3339), "until": until.Format(time.RFC3339),
			"action": "order.created", "subject": subject, "query": "nEEdle",
		}, match)
		require.Empty(t, searchAudit(t, admin, map[string]string{"subject": strings.ToLower(subject)}).Items)
		require.Empty(t, searchAudit(t, admin, map[string]string{"action": "order.create"}).Items)
	})
}

func TestAuditSearchPaginationAndLegacyList(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		// Later IDs have earlier timestamps. Both endpoints must sort by ID.
		want := make([]contract.AuditEntry, 101)
		for i := range want {
			want[len(want)-1-i] = insertAuditEntry(t, pool, contract.User{}, "order.created",
				"batch-"+strconv.Itoa(i), "", base.Add(-time.Duration(i)*time.Minute))
		}
		old := fetch[[]contract.AuditEntry](t, admin, "GET", "/api/admin/audit", nil)
		require.Equal(t, want[:100], old)
		filter := map[string]string{"action": "order.created"}
		for offset := 0; offset < len(want); offset += 20 {
			page := searchAudit(t, admin, filter)
			end := min(offset+20, len(want))
			require.Equal(t, want[offset:end], page.Items)
			if end == len(want) {
				require.Empty(t, page.NextBefore)
				break
			}
			require.Equal(t, want[end-1].ID, page.NextBefore)
			filter["before"] = page.NextBefore
			if offset == 0 {
				insertAuditEntry(t, pool, contract.User{}, "order.created", "arrived-later", "", base)
			}
		}
		filter["before"] = want[80].ID
		exact := searchAudit(t, admin, filter)
		require.Equal(t, want[81:], exact.Items)
		require.Empty(t, exact.NextBefore)
		filter["before"] = want[100].ID
		require.Equal(t, contract.AuditPage{Items: []contract.AuditEntry{}}, searchAudit(t, admin, filter))
	})
}
