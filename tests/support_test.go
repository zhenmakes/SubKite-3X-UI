// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"crypto/rand"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/adapters/demopanel"
	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/testdb"
)

func supportChange(enabled bool, revision int, reason string) map[string]any {
	return map[string]any{"enabled": enabled, "revision": revision, "reason": reason}
}

func supportAccount(t *testing.T, admin *browser, id, role string, revision int) contract.AdminUser {
	t.Helper()
	for _, user := range fetch[[]contract.AdminUser](t, admin, "GET", "/api/admin/users", nil) {
		if user.ID == id {
			require.Equal(t, role, user.Role)
			require.Equal(t, revision, user.SupportRevision)
			return user
		}
	}
	t.Fatal("target account missing from admin user list")
	return contract.AdminUser{}
}

func supportLogin(t *testing.T, origin string, creds contract.Credentials, id, role string) *browser {
	t.Helper()
	b := newBrowser(t, origin)
	login := fetch[contract.User](t, b, "POST", "/api/auth/login", creds)
	require.Equal(t, role, login.Role)
	require.True(t, login.ID == id && login.Email == creds.Email)
	require.True(t, login == fetch[contract.User](t, b, "GET", "/api/me", nil))
	return b
}

func TestSupportGrantAndRevoke(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		operator := fetch[contract.User](t, admin, "GET", "/api/me", nil)
		userURL := userOrigin(t, pool)
		first := newBrowser(t, userURL)
		creds := register(t, first)
		id := fetch[contract.User](t, first, "GET", "/api/me", nil).ID
		second := supportLogin(t, userURL, creds, id, "user")
		path := "/api/admin/users/" + id + "/support"
		grant := supportChange(true, 1, "加入客服轮值")
		revoke := supportChange(false, 2, "结束客服轮值")
		supportAccount(t, admin, id, "user", 1)
		newBrowser(t, admin.origin).request(t, "POST", path, grant, 401)
		first.request(t, "POST", path, grant, 404)
		admin.request(t, "POST", "/api/admin/users/"+operator.ID+"/support", grant, 409)
		admin.request(t, "POST", path, supportChange(false, 1, "保持原状"), 409)
		for _, field := range []string{"enabled", "revision", "reason"} {
			input := supportChange(true, 1, "缺少字段")
			delete(input, field)
			admin.request(t, "POST", path, input, 400)
		}
		for _, input := range []map[string]any{
			supportChange(true, 0, "无效版本"), supportChange(true, -1, "负数版本"),
			{"enabled": nil, "revision": 1, "reason": "空状态"},
			supportChange(true, 1, " 短 "),
			supportChange(true, 1, strings.Repeat("字", 301)),
		} {
			admin.request(t, "POST", path, input, 400)
		}
		accountSessions(t, first, 2)
		require.NotEmpty(t, fetch[contract.Message](t, admin, "POST", path, grant).Message)
		supportAccount(t, admin, id, "support", 2)
		for _, old := range []*browser{first, second} {
			old.request(t, "GET", "/api/me", nil, 401)
			old.request(t, "GET", adminTicketsPath, nil, 404)
		}
		first = supportLogin(t, admin.origin, creds, id, "support")
		second = supportLogin(t, admin.origin, creds, id, "support")
		personal := supportLogin(t, userURL, creds, id, "support")
		first.request(t, "POST", path, revoke, 403)
		stale := admin.request(t, "POST", path, supportChange(false, 1, "过期版本"), 409)
		require.Equal(t, "support_conflict", ticketResponse[contract.Error](t, stale).Code)
		admin.request(t, "POST", path, supportChange(true, 2, "重复授权"), 409)
		accountSessions(t, first, 2)
		second.request(t, "GET", adminTicketsPath, nil, 200)
		require.NotEmpty(t, fetch[contract.Message](t, admin, "POST", path, revoke).Message)
		supportAccount(t, admin, id, "user", 3)
		for _, old := range []*browser{first, second} {
			old.request(t, "GET", "/api/me", nil, 401)
			old.request(t, "GET", adminTicketsPath, nil, 401)
		}
		personal.request(t, "GET", "/api/me", nil, 401)
		first.request(t, "POST", "/api/auth/login", creds, 401)
		regular := supportLogin(t, userURL, creds, id, "user")
		regular.request(t, "GET", adminTicketsPath, nil, 404)
		admin.request(t, "POST", path, grant, 409)
		regular.request(t, "GET", "/api/me", nil, 200)

		var actions []string
		for _, event := range fetch[[]contract.AuditEntry](t, admin, "GET", "/api/admin/audit", nil) {
			if strings.HasPrefix(event.Action, "user.support_") {
				require.True(t, event.Actor == operator.Email && event.Subject == id)
				actions = append(actions, event.Action+" "+event.Detail)
			}
		}
		require.ElementsMatch(t, []string{"user.support_granted 加入客服轮值", "user.support_revoked 结束客服轮值"}, actions)
	})
}

func TestSupportDisableAndAuditRollback(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		b := newBrowser(t, userOrigin(t, pool))
		creds := register(t, b)
		id := fetch[contract.User](t, b, "GET", "/api/me", nil).ID
		base := "/api/admin/users/" + id
		reason := contract.Reason{Reason: "账号状态调整"}
		grant := supportChange(true, 1, "加入轮值")
		blockAudit := func(block bool) {
			t.Helper()
			query := "ALTER TABLE audit_log RENAME TO unavailable_audit_log"
			if !block {
				query = "ALTER TABLE unavailable_audit_log RENAME TO audit_log"
			}
			_, err := pool.ExecContext(t.Context(), query)
			require.NoError(t, err)
		}
		// A failed audit write must preserve both the role and the session.
		blockAudit(true)
		admin.request(t, "POST", base+"/support", grant, 500)
		supportAccount(t, admin, id, "user", 1)
		b.request(t, "GET", "/api/me", nil, 200)
		b.request(t, "GET", adminTicketsPath, nil, 404)
		blockAudit(false)
		admin.request(t, "POST", base+"/support", grant, 200)
		agent := supportLogin(t, admin.origin, creds, id, "support")
		blockAudit(true)
		admin.request(t, "POST", base+"/support", supportChange(false, 2, "退出轮值"), 500)
		admin.request(t, "POST", base+"/disable", reason, 500)
		require.Empty(t, supportAccount(t, admin, id, "support", 2).DisabledAt)
		agent.request(t, "GET", adminTicketsPath, nil, 200)
		blockAudit(false)

		admin.request(t, "POST", base+"/disable", reason, 200)
		agent.request(t, "GET", adminTicketsPath, nil, 401)
		agent.request(t, "POST", "/api/auth/login", creds, 401)
		require.NotEmpty(t, supportAccount(t, admin, id, "user", 3).DisabledAt)
		admin.request(t, "POST", base+"/support", supportChange(true, 3, "账号已禁用"), 409)
		admin.request(t, "POST", base+"/enable", reason, 200)
		require.Empty(t, supportAccount(t, admin, id, "user", 3).DisabledAt)
		agent.request(t, "GET", "/api/me", nil, 401)
		agent.request(t, "POST", "/api/auth/login", creds, 401)
		regular := supportLogin(t, b.origin, creds, id, "user")
		regular.request(t, "GET", adminTicketsPath, nil, 404)

	})
}

func TestSupportOnlyTicketAdministration(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		b := newBrowser(t, userOrigin(t, pool))
		owner := newBrowser(t, b.origin)
		creds := register(t, b)
		id := fetch[contract.User](t, b, "GET", "/api/me", nil).ID
		register(t, owner)
		customer := fetch[contract.User](t, owner, "GET", "/api/me", nil)
		path := "/api/admin/users/" + id + "/support"
		admin.request(t, "POST", path, supportChange(true, 1, "分配客服"), 200)
		agent := supportLogin(t, admin.origin, creds, id, "support")
		for _, resource := range []string{
			"settings", "overview", "users", "plans", "lines", "panels", "orders", "subscriptions", "audit",
		} {
			agent.request(t, "GET", "/api/admin/"+resource, nil, 403)
		}
		// Deny the route before parsing the body or looking up an object.
		for _, resource := range []string{
			"settings", "plans", "plans/duo", "lines", "lines/QA", "lines/QA/remove", "panels",
			"panels/example", "panels/example/check", "panels/example/remove", "orders/example/retry",
			"subscriptions/example/pause", "subscriptions/example/resume",
			"users/" + customer.ID + "/disable", "users/" + customer.ID + "/enable",
		} {
			agent.request(t, "POST", "/api/admin/"+resource, contract.Reason{Reason: "权限检查"}, 403)
		}
		agent.request(t, "POST", "/api/admin/users/"+customer.ID+"/support", supportChange(true, 1, "转授客服"), 403)

		opened := fetch[contract.TicketDetail](t, owner, "POST", ticketsPath, ticketInput())
		staff := adminTicketsPath + "/" + opened.Ticket.ID
		agent.request(t, "GET", ticketsPath+"/"+opened.Ticket.ID, nil, 404)
		personal := supportLogin(t, b.origin, creds, id, "support")
		personal.request(t, "GET", ticketsPath+"/"+opened.Ticket.ID, nil, 404)
		require.Empty(t, fetch[contract.TicketPage](t, personal, "GET", ticketsPath, nil).Items)
		page := fetch[contract.TicketPage](t, agent, "GET", adminTicketsPath+"?status=waiting_staff", nil)
		require.Equal(t, []contract.Ticket{opened.Ticket}, page.Items)
		require.Equal(t, 1, page.WaitingCount)
		require.Equal(t, opened, fetch[contract.TicketDetail](t, agent, "GET", staff, nil))
		for _, staffMember := range []*browser{agent, admin} {
			staffMember.request(t, "GET", staff+"/context", nil, 404)
		}
		reply := ticketReply(opened.Ticket.Revision, "客服已受理", false)
		answered := fetch[contract.TicketDetail](t, agent, "POST", staff+"/reply", reply)
		require.Equal(t, "waiting_user", answered.Ticket.Status)
		require.Len(t, answered.Messages, 2)
		require.True(t, answered.Messages[1].Staff)
		require.Equal(t, answered, fetch[contract.TicketDetail](t, owner, "GET", ticketsPath+"/"+opened.Ticket.ID, nil))
		checkUnread(t, owner, 1)

		// Personal tickets still belong to the support user's own account.
		own := fetch[contract.TicketDetail](t, personal, "POST", ticketsPath, ticketInput())
		require.Len(t, own.Messages, 1)
		require.False(t, own.Messages[0].Staff)
		admin.request(t, "POST", path, supportChange(false, 2, "撤回权限"), 200)
		pending := ticketReply(answered.Ticket.Revision, "继续处理", true)
		agent.request(t, "POST", staff+"/reply", pending, 401)
		agent.request(t, "POST", "/api/auth/login", creds, 401)
		regular := supportLogin(t, b.origin, creds, id, "user")
		regular.request(t, "POST", staff+"/reply", pending, 404)
		regular.request(t, "GET", staff+"/context", nil, 404)
		require.Equal(t, own, fetch[contract.TicketDetail](t, regular, "GET", ticketsPath+"/"+own.Ticket.ID, nil))
		require.Equal(t, answered, fetch[contract.TicketDetail](t, admin, "GET", staff, nil))
		checkUnread(t, owner, 1)
	})
}

func TestSupportTicketContextPrivacy(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		key, err := pool.AppSecret(t.Context())
		require.NoError(t, err)
		orders, err := commerce.New(pool, demopanel.Panel{Pool: pool}, key, true)
		require.NoError(t, err)
		startWorker(t, orders)
		userURL, adminURL := shopOrigins(t, pool, orders, key)
		admin, owner := newBrowser(t, adminURL), newBrowser(t, userURL)
		admin.request(t, "POST", "/api/setup", contract.SetupRequest{Email: "admin@example.test", Password: rand.Text()}, 200)
		applicant := newBrowser(t, userURL)
		creds := register(t, applicant)
		id := fetch[contract.User](t, applicant, "GET", "/api/me", nil).ID
		reason := "internal-" + rand.Text()
		admin.request(t, "POST", "/api/admin/users/"+id+"/support", supportChange(true, 1, reason), 200)
		agent := supportLogin(t, adminURL, creds, id, "support")
		personal := supportLogin(t, userURL, creds, id, "support")
		account := register(t, owner)
		customer := fetch[contract.User](t, owner, "GET", "/api/me", nil)
		purchase := func() contract.Order {
			t.Helper()
			return fetch[contract.Order](t, owner, "POST", "/api/orders", contract.Purchase{
				PlanID: "duo", Kind: "purchase", RequestID: rand.Text(),
			})
		}
		order := grantAndWait(t, admin, owner, purchase())
		other := purchase()
		token := strings.TrimPrefix(issue(t, owner, order.SubscriptionID, account.Password), "/sub/")
		sub := onlySubscription(t, owner)
		agent.request(t, "GET", "/api/orders/"+order.ID, nil, 404)
		personal.request(t, "GET", "/api/orders/"+order.ID, nil, 404)
		require.Empty(t, fetch[[]contract.Order](t, personal, "GET", "/api/orders", nil))
		require.Empty(t, fetch[[]contract.Subscription](t, personal, "GET", "/api/subscriptions", nil))

		pending := ticketInput()
		pending["resourceType"], pending["resourceId"] = "order", other.ID
		open := fetch[contract.TicketDetail](t, owner, "POST", ticketsPath, pending)
		pendingPath := adminTicketsPath + "/" + open.Ticket.ID + "/context"
		context := ticketResponse[contract.TicketContext](t, agent.request(t, "GET", pendingPath, nil, 200),
			customer.ID, customer.Email, token, order.ID, sub.ID)
		require.Equal(t, other.ID, context.ResourceID)
		require.Equal(t, "pending", context.Status)
		require.Equal(t, other.CreatedAt, context.UpdatedAt)

		for _, tc := range []struct{ kind, resource, hidden string }{
			{"order", order.ID, sub.ID}, {"subscription", sub.ID, order.ID},
		} {
			in := ticketInput()
			in["resourceType"], in["resourceId"] = tc.kind, tc.resource
			detail := fetch[contract.TicketDetail](t, owner, "POST", ticketsPath, in)
			path := adminTicketsPath + "/" + detail.Ticket.ID + "/context"
			newBrowser(t, adminURL).request(t, "GET", path, nil, 401)
			owner.request(t, "GET", path, nil, 404)
			hidden := []string{
				customer.ID, customer.Email, account.Password, sessionToken(t, owner), token, "/sub/",
				tc.hidden, other.ID, reason, in["body"], in["requestId"], grantReason,
			}
			read := func(b *browser) contract.TicketContext {
				t.Helper()
				return ticketResponse[contract.TicketContext](t, b.request(t, "GET", path, nil, 200), hidden...)
			}
			got := read(agent)
			require.Equal(t, got, read(admin))
			require.Equal(t, tc.kind, got.ResourceType)
			require.Equal(t, tc.resource, got.ResourceID)
			_, err := time.Parse(time.RFC3339Nano, got.UpdatedAt)
			require.NoError(t, err)
			if tc.kind == "order" {
				require.Equal(t, order.PlanName, got.PlanName)
				require.Equal(t, order.Status, got.Status)
				require.Equal(t, order.Lines, got.Lines)
				require.Empty(t, got.ExpiresAt)
				continue
			}
			require.Equal(t, sub.PlanName, got.PlanName)
			require.Equal(t, sub.Status, got.Status)
			require.Equal(t, sub.ExpiresAt, got.ExpiresAt)
			require.Equal(t, sub.UpdatedAt, got.UpdatedAt)
			require.Equal(t, sub.Lines, got.Lines)
			// Read the current state without exposing the administrative note.
			admin.request(t, "POST", "/api/admin/subscriptions/"+sub.ID+"/pause", contract.Reason{Reason: reason}, 200)
			require.Equal(t, "paused", read(agent).Status)
		}
		admin.request(t, "POST", "/api/admin/users/"+id+"/support", supportChange(false, 2, "撤回客服"), 200)
		agent.request(t, "GET", pendingPath, nil, 401)
		supportLogin(t, userURL, creds, id, "user").request(t, "GET", pendingPath, nil, 404)
	})
}

func TestSupportConcurrentGrant(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		target := newBrowser(t, userOrigin(t, pool))
		register(t, target)
		id := fetch[contract.User](t, target, "GET", "/api/me", nil).ID
		path := "/api/admin/users/" + id + "/support"
		winners := make(chan string, 2)
		t.Run("same revision", func(t *testing.T) {
			for _, reason := range []string{"first", "second"} {
				t.Run(reason, func(t *testing.T) {
					t.Parallel()
					data := admin.request(t, "POST", path, supportChange(true, 1, reason), 200, 409)
					var problem contract.Error
					require.NoError(t, json.Unmarshal(data, &problem))
					if problem.Code == "" {
						winners <- reason
					} else {
						require.Equal(t, "support_conflict", problem.Code)
					}
				})
			}
		})
		require.Len(t, winners, 1)
		supportAccount(t, admin, id, "support", 2)
		target.request(t, "GET", "/api/me", nil, 401)
		var reasons []string
		for _, event := range fetch[[]contract.AuditEntry](t, admin, "GET", "/api/admin/audit", nil) {
			if event.Action == "user.support_granted" && event.Subject == id {
				reasons = append(reasons, event.Detail)
			}
		}
		require.Equal(t, []string{<-winners}, reasons)
	})
}
