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
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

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
	ticketsPath      = "/api/tickets"
	adminTicketsPath = "/api/admin/tickets"
)

func ticketInput() map[string]string {
	return map[string]string{
		"subject": "咨询套餐", "body": "请协助核对套餐信息", "requestId": rand.Text(),
		"resourceType": "none", "resourceId": "",
	}
}

func ticketReply(revision int, body string, closeTicket bool) map[string]any {
	return map[string]any{"requestId": rand.Text(), "revision": revision, "body": body, "close": closeTicket}
}

func ticketResponse[T any](t *testing.T, data []byte, private ...string) T {
	t.Helper()
	for _, value := range private {
		require.False(t, bytes.Contains(data, []byte(value)), "unexpected private data in ticket response")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var result T
	require.True(t, decoder.Decode(&result) == nil, "unexpected ticket response fields")
	return result
}

func TestTicketsAccessAndResourceOwnership(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		key, err := pool.AppSecret(t.Context())
		require.NoError(t, err)
		orders, err := commerce.New(pool, demopanel.Panel{Pool: pool}, key, true)
		require.NoError(t, err)
		startWorker(t, orders)
		server := httptest.NewServer(httpapi.New(pool, auth.New(pool, false), orders, key))
		t.Cleanup(server.Close)
		guest, owner, other := newBrowser(t, server.URL), newBrowser(t, server.URL), newBrowser(t, server.URL)
		register(t, owner)
		register(t, other)
		pending := fetch[contract.Order](t, owner, "POST", "/api/orders", contract.Purchase{
			PlanID: "duo", Kind: "purchase", RequestID: rand.Text(),
		})
		order := payAndWait(t, owner, pending)
		guest.request(t, "GET", ticketsPath, nil, 401)
		guest.request(t, "POST", ticketsPath, ticketInput(), 401)
		staffGuest := newBrowser(t, admin.origin)
		staffGuest.request(t, "GET", adminTicketsPath, nil, 401)
		owner.request(t, "GET", adminTicketsPath, nil, 404)
		for _, resource := range []struct{ kind, id string }{
			{"order", order.ID}, {"subscription", order.SubscriptionID},
		} {
			in := ticketInput()
			in["resourceType"], in["resourceId"] = resource.kind, resource.id
			other.request(t, "POST", ticketsPath, in, 404)
			detail := fetch[contract.TicketDetail](t, owner, "POST", ticketsPath, in)
			require.Equal(t, resource.kind, detail.Ticket.ResourceType)
			require.Equal(t, resource.id, detail.Ticket.ResourceID)
			own := ticketsPath + "/" + detail.Ticket.ID
			staff := adminTicketsPath + "/" + detail.Ticket.ID
			require.Equal(t, detail, fetch[contract.TicketDetail](t, owner, "GET", own, nil))
			require.Equal(t, detail, fetch[contract.TicketDetail](t, admin, "GET", staff, nil))
			for _, tc := range []struct {
				b      *browser
				path   string
				status int
			}{
				{guest, own, 401}, {staffGuest, staff, 401}, {owner, staff, 404}, {other, own, 404}, {admin, own, 404},
			} {
				tc.b.request(t, "GET", tc.path, nil, tc.status)
				tc.b.request(t, "POST", tc.path+"/reply", ticketReply(detail.Ticket.Revision, "请求关闭", true), tc.status)
			}
		}
		require.Equal(t, contract.TicketPage{Items: []contract.Ticket{}}, fetch[contract.TicketPage](t, other, "GET", ticketsPath, nil))
		require.Equal(t, 2, fetch[contract.TicketPage](t, admin, "GET", adminTicketsPath, nil).WaitingCount)
	})
}

func TestTicketsValidation(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		owner := newBrowser(t, userOrigin(t, pool))
		register(t, owner)
		for _, query := range []string{"?before=0", "?before=-1", "?before=9223372036854775808", "?status=unknown"} {
			owner.request(t, "GET", ticketsPath+query, nil, 400)
			admin.request(t, "GET", adminTicketsPath+query, nil, 400)
		}
		for _, tc := range []struct{ field, value string }{
			{"subject", " 题 "}, {"subject", strings.Repeat("题", 81)},
			{"body", " 文 "}, {"body", strings.Repeat("文", 2001)},
			{"body", "下载地址 /sub/example"}, {"body", "https://example.test/mihomo/sample"},
			{"resourceType", "unknown"}, {"resourceId", "unexpected"}, {"resourceType", "order"},
			{"requestId", "1234567"}, {"requestId", strings.Repeat("x", 129)}, {"requestId", "example\nkey"},
			{"requestId", "invalid标识"}, {"ownerId", "extra-field"},
		} {
			in := ticketInput()
			in[tc.field] = tc.value
			owner.request(t, "POST", ticketsPath, in, 400)
		}
		missingResource := ticketInput()
		delete(missingResource, "resourceId")
		owner.request(t, "POST", ticketsPath, missingResource, 400)
		require.Empty(t, fetch[contract.TicketPage](t, admin, "GET", adminTicketsPath, nil).Items)
		valid := ticketInput()
		valid["subject"], valid["body"], valid["requestId"] = strings.Repeat("题", 80), strings.Repeat("文", 2000), strings.Repeat("x", 128)
		detail := fetch[contract.TicketDetail](t, owner, "POST", ticketsPath, valid)
		own := ticketsPath + "/" + detail.Ticket.ID
		staff := adminTicketsPath + "/" + detail.Ticket.ID
		for _, body := range []string{" ", "字", strings.Repeat("字", 2001), "/sub/example", "/mihomo/example"} {
			reply := ticketReply(detail.Ticket.Revision, body, false)
			owner.request(t, "POST", own+"/reply", reply, 400)
			admin.request(t, "POST", staff+"/reply", reply, 400)
		}
		owner.request(t, "POST", own+"/reply", ticketReply(0, "继续咨询", false), 400)
		missingClose := ticketReply(detail.Ticket.Revision, "继续咨询", false)
		delete(missingClose, "close")
		admin.request(t, "POST", staff+"/reply", missingClose, 400)
		require.Equal(t, detail, fetch[contract.TicketDetail](t, owner, "GET", own, nil))
		checkUnread(t, owner, 0)
	})
}

func TestTicketsConversationAndPrivacy(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		owner := newBrowser(t, userOrigin(t, pool))
		credentials := register(t, owner)
		user := fetch[contract.User](t, owner, "GET", "/api/me", nil)
		operator := fetch[contract.User](t, admin, "GET", "/api/me", nil)
		in := ticketInput()
		staffReply := ticketReply(1, "需要进一步说明", false)
		userReply := ticketReply(2, "补充问题描述", false)
		closeTicket := ticketReply(3, "已处理并确认", true)
		secrets := []string{
			credentials.Password, sessionToken(t, owner), sessionToken(t, admin), in["requestId"],
			staffReply["requestId"].(string), userReply["requestId"].(string), closeTicket["requestId"].(string),
		}
		private := append(secrets, user.Email, operator.Email, user.ID, operator.ID)
		detail := func(b *browser, method, path string, body any) contract.TicketDetail {
			t.Helper()
			data := b.request(t, method, path, body, 200)
			return ticketResponse[contract.TicketDetail](t, data, private...)
		}
		created := detail(owner, "POST", ticketsPath, in)
		id := created.Ticket.ID
		require.NotEmpty(t, id)
		require.Equal(t, in["subject"], created.Ticket.Subject)
		require.Equal(t, "waiting_staff", created.Ticket.Status)
		require.Equal(t, 1, created.Ticket.Revision)
		own := ticketsPath + "/" + id
		staff := adminTicketsPath + "/" + id
		require.Equal(t, created, detail(owner, "POST", ticketsPath, in))
		in["subject"] = "更换主题"
		owner.request(t, "POST", ticketsPath, in, 409)
		in["subject"] = created.Ticket.Subject

		replied := detail(admin, "POST", staff+"/reply", staffReply)
		require.Equal(t, "waiting_user", replied.Ticket.Status)
		require.Equal(t, 2, replied.Ticket.Revision)
		require.Equal(t, replied, detail(admin, "POST", staff+"/reply", staffReply))
		// Retrying a create after a reply returns the current conversation.
		require.Equal(t, replied, detail(owner, "POST", ticketsPath, in))
		staffReply["close"] = true
		admin.request(t, "POST", staff+"/reply", staffReply, 409)
		staffReply["close"] = false
		owner.request(t, "POST", own+"/reply", ticketReply(1, "过期回复", false), 409)
		followup := detail(owner, "POST", own+"/reply", userReply)
		require.Equal(t, "waiting_staff", followup.Ticket.Status)
		require.Equal(t, 3, followup.Ticket.Revision)
		closed := detail(admin, "POST", staff+"/reply", closeTicket)
		require.Equal(t, "closed", closed.Ticket.Status)
		require.Equal(t, 4, closed.Ticket.Revision)
		require.Equal(t, closed, detail(admin, "POST", staff+"/reply", closeTicket))
		require.Equal(t, closed, detail(owner, "POST", own+"/reply", userReply))
		owner.request(t, "POST", own+"/reply", ticketReply(4, "继续咨询", false), 409)
		admin.request(t, "POST", staff+"/reply", ticketReply(4, "重复结单", true), 409)
		require.Equal(t, closed, detail(owner, "GET", own, nil))
		require.Equal(t, closed, detail(admin, "GET", staff, nil))

		want := []struct {
			kind  string
			staff bool
			body  string
		}{
			{"created", false, in["body"]}, {"replied", true, staffReply["body"].(string)},
			{"replied", false, userReply["body"].(string)}, {"closed", true, closeTicket["body"].(string)},
		}
		require.Len(t, closed.Messages, len(want))
		require.Equal(t, created.Ticket.CreatedAt, closed.Ticket.CreatedAt)
		last, err := time.Parse(time.RFC3339Nano, closed.Ticket.CreatedAt)
		require.NoError(t, err)
		var bodies []string
		for i, expected := range want {
			msg := closed.Messages[i]
			require.Equal(t, expected.kind, msg.Kind)
			require.Equal(t, expected.staff, msg.Staff)
			require.Equal(t, expected.body, msg.Body)
			require.Equal(t, i+1, msg.Revision)
			sent, err := time.Parse(time.RFC3339Nano, msg.CreatedAt)
			require.NoError(t, err)
			require.False(t, sent.Before(last))
			last = sent
			bodies = append(bodies, msg.Body)
		}
		updated, err := time.Parse(time.RFC3339Nano, closed.Ticket.UpdatedAt)
		require.NoError(t, err)
		require.False(t, updated.Before(last))
		// Message text belongs only in authorized detail views. Audit actors
		// remain available to administrators, without duplicating identity in detail.
		hidden := append(private, bodies...)
		for _, data := range [][]byte{
			owner.request(t, "GET", ticketsPath, nil, 200),
			admin.request(t, "GET", adminTicketsPath, nil, 200),
		} {
			page := ticketResponse[contract.TicketPage](t, data, hidden...)
			require.Equal(t, []contract.Ticket{closed.Ticket}, page.Items)
			require.Zero(t, page.WaitingCount)
		}
		feed := ticketResponse[contract.NotificationPage](t, owner.request(t, "GET", notificationsPath, nil, 200), hidden...)
		require.Len(t, feed.Items, 2)
		for i, kind := range []string{"ticket.closed", "ticket.replied"} {
			require.Equal(t, kind, feed.Items[i].Kind)
			require.Equal(t, id, feed.Items[i].ResourceID)
		}
		checkUnread(t, owner, 2)
		events := ticketResponse[[]contract.AuditEntry](t, admin.request(t, "GET", "/api/admin/audit", nil, 200), append(secrets, bodies...)...)
		actions := map[string]int{}
		for _, event := range events {
			if strings.HasPrefix(event.Action, "ticket.") {
				require.Equal(t, id, event.Subject)
				require.False(t, strings.Contains(event.Detail, user.Email) || strings.Contains(event.Detail, operator.Email))
				actions[event.Action]++
			}
		}
		require.Equal(t, map[string]int{"ticket.created": 1, "ticket.replied": 2, "ticket.closed": 1}, actions)
	})
}

func TestTicketsPaginationAndWaitingCounts(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		owner := newBrowser(t, userOrigin(t, pool))
		register(t, owner)
		ids := make([]string, 21)
		for i := range ids {
			in := ticketInput()
			in["subject"] += strconv.Itoa(i)
			ids[i] = fetch[contract.TicketDetail](t, owner, "POST", ticketsPath, in).Ticket.ID
		}
		// A second customer contributes to the staff queue only.
		other := newBrowser(t, owner.origin)
		register(t, other)
		own := fetch[contract.TicketDetail](t, other, "POST", ticketsPath, ticketInput())
		require.Equal(t, 22, fetch[contract.TicketPage](t, admin, "GET", adminTicketsPath, nil).WaitingCount)
		admin.request(t, "POST", adminTicketsPath+"/"+ids[0]+"/reply", ticketReply(1, "请确认", false), 200)
		checkPages := func(b *browser, path, newest string, waiting int) {
			t.Helper()
			first := fetch[contract.TicketPage](t, b, "GET", path, nil)
			require.Equal(t, waiting, first.WaitingCount)
			require.Len(t, first.Items, 20)
			require.Equal(t, newest, first.Items[0].ID)
			for i, item := range first.Items[1:] {
				require.Equal(t, ids[20-i], item.ID)
			}
			cursor, err := strconv.ParseInt(first.NextBefore, 10, 64)
			require.NoError(t, err)
			require.Positive(t, cursor)
			separator := "?"
			if strings.Contains(path, "?") {
				separator = "&"
			}
			second := fetch[contract.TicketPage](t, b, "GET", path+separator+"before="+first.NextBefore, nil)
			require.Len(t, second.Items, 1)
			require.Equal(t, ids[1], second.Items[0].ID)
			require.Empty(t, second.NextBefore)
			require.Equal(t, waiting, second.WaitingCount)
		}
		// The reply moves the oldest ticket to the top of the owner's list.
		// The filtered staff queue instead starts with the second customer's ticket.
		checkPages(owner, ticketsPath, ids[0], 1)
		checkPages(admin, adminTicketsPath+"?status=waiting_staff", own.Ticket.ID, 21)
		closed := fetch[contract.TicketDetail](t, owner, "POST", ticketsPath+"/"+ids[1]+"/reply", ticketReply(1, "自行解决", true))
		require.Equal(t, "closed", closed.Ticket.Status)
		require.Len(t, closed.Messages, 2)
		require.False(t, closed.Messages[1].Staff)
		require.Equal(t, "closed", closed.Messages[1].Kind)
		for _, tc := range []struct {
			b       *browser
			path    string
			waiting int
		}{{owner, ticketsPath, 1}, {admin, adminTicketsPath, 20}} {
			page := fetch[contract.TicketPage](t, tc.b, "GET", tc.path+"?status=closed", nil)
			require.Equal(t, []contract.Ticket{closed.Ticket}, page.Items)
			require.Equal(t, tc.waiting, page.WaitingCount)
			empty := fetch[contract.TicketPage](t, tc.b, "GET", tc.path+"?before=1", nil)
			require.Equal(t, contract.TicketPage{Items: []contract.Ticket{}, WaitingCount: tc.waiting}, empty)
		}
		exact := fetch[contract.TicketPage](t, admin, "GET", adminTicketsPath+"?status=waiting_staff", nil)
		require.Len(t, exact.Items, 20)
		require.Empty(t, exact.NextBefore)
		reply := fetch[contract.TicketPage](t, owner, "GET", ticketsPath+"?status=waiting_user", nil)
		require.Len(t, reply.Items, 1)
		require.Equal(t, ids[0], reply.Items[0].ID)
		require.Equal(t, 1, reply.WaitingCount)
		require.Zero(t, fetch[contract.TicketPage](t, other, "GET", ticketsPath, nil).WaitingCount)
	})
}

func TestTicketsConcurrentReplyAndClose(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		owner := newBrowser(t, userOrigin(t, pool))
		register(t, owner)
		start := fetch[contract.TicketDetail](t, owner, "POST", ticketsPath, ticketInput())
		own := ticketsPath + "/" + start.Ticket.ID
		staff := adminTicketsPath + "/" + start.Ticket.ID
		winners := make(chan bool, 2)
		t.Run("same revision", func(t *testing.T) {
			for _, tc := range []struct {
				name  string
				b     *browser
				path  string
				staff bool
			}{{"reply", admin, staff, true}, {"close", owner, own, false}} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					data := tc.b.request(t, "POST", tc.path+"/reply", ticketReply(start.Ticket.Revision, tc.name, !tc.staff), 200, 409)
					var problem contract.Error
					require.NoError(t, json.Unmarshal(data, &problem))
					if problem.Code == "" {
						winners <- tc.staff
					}
				})
			}
		})
		require.Len(t, winners, 1)
		answered := <-winners
		saved := fetch[contract.TicketDetail](t, owner, "GET", own, nil)
		require.Equal(t, saved, fetch[contract.TicketDetail](t, admin, "GET", staff, nil))
		require.Equal(t, 2, saved.Ticket.Revision)
		require.Len(t, saved.Messages, 2)
		require.Equal(t, answered, saved.Messages[1].Staff)
		if answered {
			require.Equal(t, "waiting_user", saved.Ticket.Status)
			checkUnread(t, owner, 1)
		} else {
			require.Equal(t, "closed", saved.Ticket.Status)
			checkUnread(t, owner, 0)
		}
	})
}
