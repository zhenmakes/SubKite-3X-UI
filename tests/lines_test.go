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
	"maps"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/adapters/demopanel"
	"subkite.local/subscriptions/internal/auth"
	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/httpapi"
	"subkite.local/subscriptions/internal/testdb"
)

const (
	linesPath = "/api/admin/lines"
	plansPath = "/api/admin/plans"
)

func lineInput(code, name string) map[string]any {
	return map[string]any{
		"code": code, "name": name, "enabled": true, "panelId": "", "inboundId": 0,
		"revision": 0, "reason": "新增测试线路",
	}
}

func linePlan(codes ...string) map[string]any {
	in := map[string]any{
		"name": "测试套餐", "priceMinor": "1999", "days": 30, "quotaBytes": "4294967296",
		"topupMinor": "100", "topupBytes": "1073741824", "active": true, "reason": "配置测试套餐",
	}
	if codes != nil {
		in["lineCodes"] = codes
	}
	return in
}

func adminLine(t *testing.T, b *browser, code string) contract.AdminLine {
	t.Helper()
	lines := fetch[[]contract.AdminLine](t, b, "GET", linesPath, nil)
	i := slices.IndexFunc(lines, func(l contract.AdminLine) bool { return l.Code == code })
	require.NotEqual(t, -1, i, "line %s missing", code)
	return lines[i]
}

func adminPlan(t *testing.T, b *browser, id string) contract.AdminPlan {
	t.Helper()
	plans := fetch[[]contract.AdminPlan](t, b, "GET", plansPath, nil)
	i := slices.IndexFunc(plans, func(p contract.AdminPlan) bool { return p.ID == id })
	require.NotEqual(t, -1, i, "plan %s missing", id)
	return plans[i]
}

func TestLinesAccessAndValidation(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		guest := newBrowser(t, admin.origin)
		support := supportBrowser(t, admin, userOrigin(t, pool))
		before := fetch[[]contract.AdminLine](t, admin, "GET", linesPath, nil)
		for _, tc := range []struct {
			b      *browser
			status int
		}{{guest, 401}, {support, 403}} {
			tc.b.request(t, "GET", linesPath, nil, tc.status)
			tc.b.request(t, "POST", linesPath, lineInput("QA", "测试"), tc.status)
			change := lineInput("JP", "改名")
			change["revision"] = 1
			tc.b.request(t, "POST", linesPath+"/JP", change, tc.status)
			tc.b.request(t, "POST", linesPath+"/JP/remove", map[string]any{"revision": 1, "reason": "移除"}, tc.status)
		}
		for _, field := range []string{"enabled", "panelId", "inboundId", "revision"} {
			in := lineInput("QA", "测试")
			delete(in, field)
			admin.request(t, "POST", linesPath, in, 400)
		}
		for _, code := range []string{"A", "1A", "aB", "A.B", strings.Repeat("A", 25), "ALL", "DIRECT", "PROXY", "REJECT"} {
			admin.request(t, "POST", linesPath, lineInput(code, "测试"), 400)
		}
		panel := fetch[contract.Panel](t, admin, "POST", panelsPath, panelInput())
		for _, fields := range []map[string]any{
			{"name": "  "}, {"name": "a\nb"}, {"name": strings.Repeat("名", 49)},
			{"reason": " 短 "}, {"reason": strings.Repeat("长", 301)}, {"revision": 1},
			{"panelId": panel.ID}, {"inboundId": 1}, {"panelId": "invalid", "inboundId": 1},
			{"panelId": panel.ID, "inboundId": -1}, {"panelId": panel.ID, "inboundId": 1 << 31},
		} {
			in := lineInput("QA", "测试")
			maps.Copy(in, fields)
			admin.request(t, "POST", linesPath, in, 400)
		}
		missing := lineInput("QA", "测试")
		missing["panelId"], missing["inboundId"] = uuid.NewString(), 1
		admin.request(t, "POST", linesPath, missing, 409)
		change := lineInput("QA", "改名")
		change["revision"] = 1
		admin.request(t, "POST", linesPath+"/JP", change, 400)
		require.Equal(t, before, fetch[[]contract.AdminLine](t, admin, "GET", linesPath, nil))
		boundary := lineInput(strings.Repeat("A", 24), strings.Repeat("名", 48))
		boundary["reason"] = strings.Repeat("长", 300)
		admin.request(t, "POST", linesPath, boundary, 200)
	})
}

func TestLinesPanelAssignmentAndAudit(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		panel := fetch[contract.Panel](t, admin, "POST", panelsPath, panelInput())
		in := lineInput("QA_1-A", "映射线路")
		in["panelId"], in["inboundId"] = panel.ID, 2147483647
		line := fetch[contract.AdminLine](t, admin, "POST", linesPath, in)
		require.Equal(t, contract.AdminLine{
			Code: "QA_1-A", Name: "映射线路", Enabled: true, Revision: 1,
			PanelID: panel.ID, PanelName: panel.Name, InboundID: 2147483647,
		}, line)
		require.Equal(t, line, adminLine(t, admin, line.Code))
		admin.request(t, "POST", linesPath, lineInput(line.Code, "同一编码"), 409)
		admin.request(t, "POST", linesPath, lineInput("OTHER", line.Name), 409)
		other := lineInput("OTHER", "同一入站")
		other["panelId"], other["inboundId"] = panel.ID, line.InboundID
		admin.request(t, "POST", linesPath, other, 409)
		removePanel := panelsPath + "/" + panel.ID + "/remove"
		remove := contract.PanelRemoval{Revision: panel.Revision, Reason: "移除测试面板"}
		admin.request(t, "POST", removePanel, remove, 409)

		path := linesPath + "/" + line.Code
		in["revision"], in["reason"] = line.Revision, "解除面板映射"
		in["panelId"], in["inboundId"] = "", 0
		updated := fetch[contract.AdminLine](t, admin, "POST", path, in)
		require.Equal(t, contract.AdminLine{Code: line.Code, Name: line.Name, Enabled: true, Revision: 2}, updated)
		admin.request(t, "POST", removePanel, remove, 200)
		in["name"] = "过期改名"
		deletion := map[string]any{"revision": line.Revision, "reason": "清理测试线路"}
		for _, data := range [][]byte{
			admin.request(t, "POST", path, in, 409),
			admin.request(t, "POST", path+"/remove", deletion, 409),
		} {
			var problem contract.Error
			require.NoError(t, json.Unmarshal(data, &problem))
			require.Equal(t, "line_conflict", problem.Code)
		}
		admin.request(t, "POST", path+"/remove", map[string]any{"revision": updated.Revision, "reason": " "}, 400)
		require.Equal(t, updated, adminLine(t, admin, line.Code))
		deletion["revision"] = updated.Revision
		result := fetch[contract.Message](t, admin, "POST", path+"/remove", deletion)
		require.NotEmpty(t, result.Message)
		remaining := fetch[[]contract.AdminLine](t, admin, "GET", linesPath, nil)
		require.False(t, slices.ContainsFunc(remaining, func(l contract.AdminLine) bool { return l.Code == line.Code }))
		want := map[string]string{"line.created": "新增测试线路", "line.updated": "解除面板映射", "line.removed": "清理测试线路"}
		for _, e := range fetch[[]contract.AuditEntry](t, admin, "GET", "/api/admin/audit", nil) {
			if strings.HasPrefix(e.Action, "line.") {
				require.Contains(t, want, e.Action)
				require.Equal(t, "admin@example.test", e.Actor)
				require.Equal(t, line.Code, e.Subject)
				require.Contains(t, e.Detail, want[e.Action])
				delete(want, e.Action)
			}
		}
		require.Empty(t, want)
	})
}

func TestLinesPlanSelection(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		plan := fetch[contract.AdminPlan](t, admin, "POST", plansPath, linePlan())
		require.Equal(t, []string{"JP", "US"}, plan.LineCodes)
		require.Equal(t, []string{"日本", "美国"}, plan.Lines)
		route := plansPath + "/" + plan.ID
		in := lineInput("QA", "测试线路")
		line := fetch[contract.AdminLine](t, admin, "POST", linesPath, in)
		change := linePlan("US", line.Code)
		change["revision"] = plan.Revision
		custom := fetch[contract.AdminPlan](t, admin, "POST", route, change)
		require.NotEqual(t, plan.Revision, custom.Revision)
		require.Equal(t, []string{"US", line.Code}, custom.LineCodes)
		require.Equal(t, []string{"美国", line.Name}, custom.Lines)
		change["lineCodes"], change["revision"] = []string{line.Code, "US"}, custom.Revision
		reordered := fetch[contract.AdminPlan](t, admin, "POST", route, change)
		require.NotEqual(t, custom.Revision, reordered.Revision)
		require.Equal(t, []string{line.Code, "US"}, reordered.LineCodes)
		require.Equal(t, []string{line.Name, "美国"}, reordered.Lines)
		line.PlanCount, line.ActivePlanCount = 1, 1
		require.Equal(t, line, adminLine(t, admin, line.Code))

		path := linesPath + "/" + line.Code
		in["enabled"], in["revision"] = false, line.Revision
		admin.request(t, "POST", path, in, 409)
		require.Equal(t, line, adminLine(t, admin, line.Code))
		// Clients predating line selection omit lineCodes when unpublishing.
		delete(change, "lineCodes")
		change["active"], change["revision"] = false, reordered.Revision
		draft := fetch[contract.AdminPlan](t, admin, "POST", route, change)
		require.Equal(t, reordered.LineCodes, draft.LineCodes)
		disabled := fetch[contract.AdminLine](t, admin, "POST", path, in)
		require.False(t, disabled.Enabled)
		require.Equal(t, 1, disabled.PlanCount)
		require.Zero(t, disabled.ActivePlanCount)
		remove := map[string]any{"revision": disabled.Revision, "reason": "移除线路"}
		admin.request(t, "POST", path+"/remove", remove, 409)

		// A draft can keep a disabled line, but cannot publish or newly select it.
		draft = adminPlan(t, admin, plan.ID)
		change["revision"], change["days"] = draft.Revision, 31
		saved := fetch[contract.AdminPlan](t, admin, "POST", route, change)
		require.Equal(t, reordered.LineCodes, saved.LineCodes)
		change["active"], change["revision"] = true, saved.Revision
		admin.request(t, "POST", route, change, 409)
		require.Equal(t, saved, adminPlan(t, admin, plan.ID))
		change["active"], change["lineCodes"] = false, []string{"US"}
		replaced := fetch[contract.AdminPlan](t, admin, "POST", route, change)
		require.Equal(t, []string{"US"}, replaced.LineCodes)
		require.Zero(t, adminLine(t, admin, line.Code).PlanCount)
		change["revision"], change["lineCodes"] = replaced.Revision, []string{line.Code}
		admin.request(t, "POST", route, change, 409)
		require.Equal(t, replaced, adminPlan(t, admin, plan.ID))
		admin.request(t, "POST", path+"/remove", remove, 200)
	})
}

func TestLinesPlanLimits(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		codes := []string{"US", "JP"}
		for i := range 15 {
			code := fmt.Sprintf("L%02d", i)
			admin.request(t, "POST", linesPath, lineInput(code, "线路"+code), 200)
			codes = append(codes, code)
		}
		before := fetch[[]contract.AdminPlan](t, admin, "GET", plansPath, nil)
		for _, invalid := range [][]string{{}, {"US", "JP", "US"}, {""}, codes} {
			admin.request(t, "POST", plansPath, linePlan(invalid...), 400)
		}
		admin.request(t, "POST", plansPath, linePlan("US", "MISSING"), 409)
		require.Equal(t, before, fetch[[]contract.AdminPlan](t, admin, "GET", plansPath, nil))
		plan := fetch[contract.AdminPlan](t, admin, "POST", plansPath, linePlan(codes[:16]...))
		require.Equal(t, codes[:16], plan.LineCodes)
		change := linePlan("JP", "MISSING")
		change["revision"], change["days"] = plan.Revision, 90
		admin.request(t, "POST", plansPath+"/"+plan.ID, change, 409)
		require.Equal(t, plan, adminPlan(t, admin, plan.ID))
	})
}

func TestLinesConcurrentPublishAndDisable(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		in := lineInput("QA", "测试线路")
		line := fetch[contract.AdminLine](t, admin, "POST", linesPath, in)
		change := linePlan(line.Code)
		change["active"] = false
		plan := fetch[contract.AdminPlan](t, admin, "POST", plansPath, change)
		change["active"], change["revision"] = true, plan.Revision
		in["enabled"], in["revision"] = false, line.Revision
		t.Run("race", func(t *testing.T) {
			t.Run("publish", func(t *testing.T) {
				t.Parallel()
				admin.request(t, "POST", plansPath+"/"+plan.ID, change, 200, 409)
			})
			t.Run("disable", func(t *testing.T) {
				t.Parallel()
				admin.request(t, "POST", linesPath+"/"+line.Code, in, 200, 409)
			})
		})
		// Either operation may win. Exactly one must commit.
		saved := adminLine(t, admin, line.Code)
		require.Equal(t, adminPlan(t, admin, plan.ID).Active, saved.Enabled)
		require.Equal(t, 1, saved.PlanCount)
		if saved.Enabled {
			require.Equal(t, 1, saved.ActivePlanCount)
		} else {
			require.Zero(t, saved.ActivePlanCount)
		}
	})
}

func TestLinesCatalogRevisionsAndPrivacy(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		// The admin fixture has no checkout service. Use another local server
		// with a demo worker on the same temporary database for customer requests.
		key, err := pool.AppSecret(t.Context())
		require.NoError(t, err)
		orders, err := commerce.New(pool, demopanel.Panel{Pool: pool}, key, true)
		require.NoError(t, err)
		startWorker(t, orders)
		server := httptest.NewServer(httpapi.New(pool, auth.New(pool, false), orders, key))
		t.Cleanup(server.Close)
		owner := newBrowser(t, server.URL)
		credentials := register(t, owner)
		guest := newBrowser(t, server.URL)
		panelConfig := panelInput()
		panel := fetch[contract.Panel](t, admin, "POST", panelsPath, panelConfig)
		noSecrets := func(data []byte) {
			t.Helper()
			for _, value := range []string{*panelConfig.Token, "private-prefix", "panel.example.test", "credentials", `"token"`} {
				require.False(t, bytes.Contains(data, []byte(value)), "panel credentials or address exposed")
			}
		}
		public := func(data []byte) {
			t.Helper()
			noSecrets(data)
			for _, value := range []string{panel.ID, panel.Name, "1876543210", "panelId", "panelName", "inboundId", "lineCodes"} {
				require.False(t, bytes.Contains(data, []byte(value)), "panel mapping or admin fields exposed")
			}
		}

		unrelated := adminPlan(t, admin, "duo")
		in := lineInput("QA", "旧线路名")
		line := fetch[contract.AdminLine](t, admin, "POST", linesPath, in)
		body := linePlan(line.Code, "JP")
		original := fetch[contract.AdminPlan](t, admin, "POST", plansPath, body)
		in["name"], in["revision"] = "新线路名", line.Revision
		renamed := fetch[contract.AdminLine](t, admin, "POST", linesPath+"/"+line.Code, in)
		afterRename := adminPlan(t, admin, original.ID)
		require.NotEqual(t, original.Revision, afterRename.Revision)
		require.Equal(t, []string{renamed.Name, "日本"}, afterRename.Lines)
		in["panelId"], in["inboundId"], in["revision"] = panel.ID, 1876543210, renamed.Revision
		noSecrets(admin.request(t, "POST", linesPath+"/"+line.Code, in, 200))
		current := adminPlan(t, admin, original.ID)
		require.NotEqual(t, afterRename.Revision, current.Revision)
		require.Equal(t, unrelated, adminPlan(t, admin, unrelated.ID))
		for _, revision := range []string{original.Revision, afterRename.Revision} {
			body["revision"], body["days"] = revision, 60
			admin.request(t, "POST", plansPath+"/"+current.ID, body, 409)
			owner.request(t, "POST", "/api/orders", contract.Purchase{
				Kind: "purchase", RequestID: rand.Text(), PlanID: current.ID, PlanRevision: &revision,
			}, 409)
		}
		require.Empty(t, fetch[[]contract.Order](t, owner, "GET", "/api/orders", nil))
		catalog := guest.request(t, "GET", "/api/plans", nil, 200)
		public(catalog)
		plans := settingsResponse[[]contract.Plan](t, catalog)
		require.True(t, slices.ContainsFunc(plans, func(p contract.Plan) bool {
			return p.ID == current.ID && p.Revision == current.Revision && slices.Equal(p.Lines, afterRename.Lines)
		}))
		data := owner.request(t, "POST", "/api/orders", contract.Purchase{
			Kind: "purchase", RequestID: rand.Text(), PlanID: current.ID, PlanRevision: &current.Revision,
		}, 200)
		public(data)
		order := payAndWait(t, owner, settingsResponse[contract.Order](t, data))
		want := []contract.Line{{Code: line.Code, Name: renamed.Name, Status: "ready"}, {Code: "JP", Name: "日本", Status: "ready"}}
		require.Equal(t, want, order.Lines)
		sub := onlySubscription(t, owner)
		require.Equal(t, want, sub.Lines)
		link := issue(t, owner, sub.ID, credentials.Password)
		public(guest.request(t, "GET", link, nil, 200))
		for _, path := range []string{"/api/orders", "/api/orders/" + order.ID, "/api/subscriptions"} {
			public(owner.request(t, "GET", path, nil, 200))
		}
		for _, path := range []string{linesPath, plansPath, "/api/admin/audit"} {
			noSecrets(admin.request(t, "GET", path, nil, 200))
		}
	})
}

func TestLinesAuditFailureRollsBack(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		unused := fetch[contract.AdminLine](t, admin, "POST", linesPath, lineInput("QA", "备用线路"))
		before := fetch[[]contract.AdminLine](t, admin, "GET", linesPath, nil)
		plan := adminPlan(t, admin, "duo")
		rename := lineInput("JP", "新的名称")
		rename["revision"] = adminLine(t, admin, "JP").Revision
		replace := linePlan(unused.Code)
		replace["revision"] = plan.Revision
		_, err := pool.ExecContext(t.Context(), "ALTER TABLE audit_log RENAME TO unavailable_audit_log")
		require.NoError(t, err)
		admin.request(t, "POST", linesPath, lineInput("NEW", "新线路"), 500)
		admin.request(t, "POST", linesPath+"/JP", rename, 500)
		admin.request(t, "POST", plansPath+"/"+plan.ID, replace, 500)
		admin.request(t, "POST", linesPath+"/QA/remove", map[string]any{"revision": unused.Revision, "reason": "清理线路"}, 500)
		require.Equal(t, before, fetch[[]contract.AdminLine](t, admin, "GET", linesPath, nil))
		require.Equal(t, plan, adminPlan(t, admin, plan.ID))
	})
}
