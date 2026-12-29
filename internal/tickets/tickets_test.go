// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tickets

import (
	"database/sql"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/testdb"
)

func TestTicketInput(t *testing.T) {
	for _, invalid := range []string{"", "字", strings.Repeat("字", 81), "换\n行", "内\x00容", "内\t容", "内\xff容"} {
		require.ErrorIs(t, validateText(invalid, 80, false), ErrInvalid)
	}
	require.NoError(t, validateText(strings.Repeat("字", 80), 80, false))
	for _, key := range []string{"", "       ", "        ", "1234567", "request\x7f", "request\n", "八个中文字也不行", strings.Repeat("r", 129)} {
		_, err := normalizeMessage("问题描述", key)
		require.ErrorIs(t, err, ErrInvalid)
	}
	for _, text := range []string{" ", " 单  ", "内\x00容", strings.Repeat("字", 2001)} {
		_, err := normalizeMessage(text, "request1")
		require.ErrorIs(t, err, ErrInvalid)
	}
	body, err := normalizeMessage("  第一行\r\n第二行  ", "request1")
	require.NoError(t, err)
	require.Equal(t, "第一行\n第二行", body)
	_, err = normalizeMessage(strings.Repeat("字", 2000), strings.Repeat("r", 128))
	require.NoError(t, err)
	for _, text := range []string{
		"请检查 /sub/sample", "路径 /MIHOMO/sample", "路径 %2Fsub%2Fsample", "https://name:sample@example.invalid",
		"trojan://sample", "Authorization: bEaReR sample", "-----BEGIN OPENSSH PRIVATE KEY-----",
		"-----BEGIN PRIVATE KEY-----", "private_key=sample", "密码：示例", "密码是示例", "PWD=sample",
		`{"password": "sample"}`, "-----BEGIN PGP PRIVATE KEY BLOCK-----", "DB_PASSWORD=sample", "currentPassword: sample",
	} {
		require.ErrorIs(t, validateText(text, 80, false), ErrSensitive)
		_, err := normalizeMessage(text, "request1")
		require.ErrorIs(t, err, ErrSensitive)
	}
	for _, text := range []string{"忘记密码，如何修改？", "订阅链接如何下载？", "https://example.invalid:8080/help", "我的密码是什么？"} {
		require.NoError(t, validateText(text, 80, false))
	}
}

func exec(t *testing.T, pool *db.DB, query string, args ...any) {
	t.Helper()
	_, err := pool.ExecContext(t.Context(), query, args...)
	require.NoError(t, err)
}

func actors(t *testing.T, pool *db.DB) (string, string, string) {
	t.Helper()
	owner, other, staff := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec(t, pool, `INSERT INTO users(id,email,password_hash,role) VALUES
		($1,'owner@example.test','locked','user'),($2,'other@example.test','locked','user'),($3,'staff@example.test','locked','admin')`,
		owner, other, staff)
	return owner, other, staff
}

func countRows(t *testing.T, pool *db.DB, want int, query string, args ...any) {
	t.Helper()
	var n int
	require.NoError(t, pool.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM "+query, args...).Scan(&n))
	require.Equal(t, want, n, query)
}

func checkTicket(t *testing.T, pool *db.DB, id, status string, revision int) {
	t.Helper()
	countRows(t, pool, 1, `tickets t JOIN ticket_messages m ON m.ticket_id=t.id AND m.id=t.latest_id
		WHERE t.id=$1 AND t.status=$2 AND t.revision=$3 AND m.revision=t.revision`, id, status, revision)
	countRows(t, pool, revision, "ticket_messages WHERE ticket_id=$1", id)
	countRows(t, pool, revision, "audit_log WHERE subject=$1 AND detail IN ('user','staff')", id)
}

func sampleTicket() NewTicket {
	return NewTicket{Subject: "  使用问题 ", Body: "  请协助\r\n谢谢！  ", ResourceType: "none", RequestID: "create-1"}
}

func TestTicketOwnership(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		owner, other, staff := actors(t, pool)
		exec(t, pool, `INSERT INTO orders(id,owner_id,request_id,kind,plan_id,plan_name,amount_minor,currency,days,quota_bytes)
			VALUES ('order-one',$1,'fixture','purchase','duo','test',10,'CNY',30,100)`, owner)
		exec(t, pool, `INSERT INTO subscriptions(id,owner_id,plan_id,plan_name,quota_bytes)
			VALUES ('sub-one',$1,'duo','test',100)`, owner)
		for _, pair := range [][2]string{{"none", "order-one"}, {"order", ""}, {"subscription", ""}, {"incorrect", "sub-one"}} {
			input := sampleTicket()
			input.ResourceType, input.ResourceID = pair[0], pair[1]
			_, err := Create(ctx, pool, owner, input)
			require.ErrorIs(t, err, ErrInvalid)
		}
		for _, pair := range [][2]string{{"order", "order-one"}, {"subscription", "sub-one"}} {
			input := sampleTicket()
			input.ResourceType, input.ResourceID, input.RequestID = pair[0], pair[1], "request-"+pair[0]
			_, err := Create(ctx, pool, other, input)
			require.ErrorIs(t, err, sql.ErrNoRows)
			id, err := Create(ctx, pool, owner, input)
			require.NoError(t, err)
			countRows(t, pool, 1, "tickets WHERE id=$1 AND resource_type=$2 AND resource_id=$3", id, pair[0], pair[1])
			input.ResourceID = "changed"
			_, err = Create(ctx, pool, owner, input)
			require.ErrorIs(t, err, ErrConflict)
			reply := Reply{Body: "请结单", RequestID: "close-me", Revision: 1, Close: true}
			require.ErrorIs(t, Respond(ctx, pool, other, false, id, reply), sql.ErrNoRows)
			require.ErrorIs(t, Respond(ctx, pool, other, true, id, reply), sql.ErrNoRows)
			require.ErrorIs(t, Respond(ctx, pool, staff, false, id, reply), sql.ErrNoRows)
			checkTicket(t, pool, id, "waiting_staff", 1)
		}
		exec(t, pool, "UPDATE users SET disabled_at=CURRENT_TIMESTAMP WHERE id=$1", owner)
		_, err := Create(ctx, pool, owner, sampleTicket())
		require.ErrorIs(t, err, sql.ErrNoRows)
		countRows(t, pool, 2, "tickets")
		countRows(t, pool, 0, "notifications")
	})
}

func TestTicketReplayAfterClosure(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		owner, _, staff := actors(t, pool)
		input := sampleTicket()
		id, err := Create(ctx, pool, owner, input)
		require.NoError(t, err)
		checkTicket(t, pool, id, "waiting_staff", 1)
		countRows(t, pool, 1, `tickets t JOIN ticket_messages m ON m.ticket_id=t.id
			WHERE t.subject='使用问题' AND m.kind='created' AND NOT m.staff AND m.body=$1`, "请协助\n谢谢！")
		first := Reply{Body: "请补充描述", RequestID: input.RequestID, Revision: 1}
		// Request IDs are scoped to the actor, across both kinds of write.
		require.ErrorIs(t, Respond(ctx, pool, owner, false, id, first), ErrConflict)
		require.NoError(t, Respond(ctx, pool, staff, true, id, first))
		checkTicket(t, pool, id, "waiting_user", 2)
		follow := Reply{Body: "已补充", RequestID: "follow-up", Revision: 1}
		require.ErrorIs(t, Respond(ctx, pool, owner, false, id, follow), ErrConflict)
		follow.Revision = 2
		require.NoError(t, Respond(ctx, pool, owner, false, id, follow))
		checkTicket(t, pool, id, "waiting_staff", 3)
		last := Reply{Body: "处理完毕", RequestID: "close-it", Revision: 3, Close: true}
		require.NoError(t, Respond(ctx, pool, staff, true, id, last))
		input.Subject, input.Body = "使用问题", "请协助\n谢谢！"
		replay, err := Create(ctx, pool, owner, input)
		require.NoError(t, err)
		require.Equal(t, id, replay)
		input.Subject = "不同问题"
		_, err = Create(ctx, pool, owner, input)
		require.ErrorIs(t, err, ErrConflict)
		require.NoError(t, Respond(ctx, pool, staff, true, id, first))
		require.NoError(t, Respond(ctx, pool, owner, false, id, follow))
		require.NoError(t, Respond(ctx, pool, staff, true, id, last))
		for _, change := range []func(*Reply){
			func(r *Reply) { r.Body = "不同内容" },
			func(r *Reply) { r.Close = false },
			func(r *Reply) { r.Revision++ },
			func(r *Reply) { r.RequestID = "new-after-close"; r.Revision++ },
		} {
			modified := last
			change(&modified)
			require.ErrorIs(t, Respond(ctx, pool, staff, true, id, modified), ErrConflict)
		}
		checkTicket(t, pool, id, "closed", 4)
		countRows(t, pool, 2, "notifications")
		for _, kind := range []string{"ticket.replied", "ticket.closed"} {
			countRows(t, pool, 1, "notifications WHERE owner_id=$1 AND resource_id=$2 AND label='我的工单' AND kind=$3", owner, id, kind)
			countRows(t, pool, 1, "audit_log WHERE actor_id=$1 AND subject=$2 AND detail='staff' AND action=$3", staff, id, kind)
		}
	})
}

func TestConcurrentRetries(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		owner, _, staff := actors(t, pool)
		const n = 8
		var ids [n]string
		var errs [n]error
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() { ids[i], errs[i] = Create(ctx, pool, owner, sampleTicket()) })
		}
		wg.Wait()
		for i := range n {
			require.NoError(t, errs[i])
			require.Equal(t, ids[0], ids[i])
		}
		countRows(t, pool, 1, "tickets")
		checkTicket(t, pool, ids[0], "waiting_staff", 1)
		reply := Reply{Body: "已受理", RequestID: "one-reply", Revision: 1}
		for i := range n {
			wg.Go(func() { errs[i] = Respond(ctx, pool, staff, true, ids[0], reply) })
		}
		wg.Wait()
		for _, err := range errs {
			require.NoError(t, err)
		}
		checkTicket(t, pool, ids[0], "waiting_user", 2)
		countRows(t, pool, 1, "notifications")

		// Staff and owner submit different requests based on the same view.
		wg.Go(func() {
			errs[0] = Respond(ctx, pool, staff, true, ids[0], Reply{Body: "补充答复", RequestID: "staff-reply", Revision: 2})
		})
		wg.Go(func() {
			errs[1] = Respond(ctx, pool, owner, false, ids[0], Reply{Body: "已解决", RequestID: "owner-close", Revision: 2, Close: true})
		})
		wg.Wait()
		if errs[0] == nil {
			require.ErrorIs(t, errs[1], ErrConflict)
			checkTicket(t, pool, ids[0], "waiting_user", 3)
			countRows(t, pool, 2, "notifications")
		} else {
			require.ErrorIs(t, errs[0], ErrConflict)
			require.NoError(t, errs[1])
			checkTicket(t, pool, ids[0], "closed", 3)
			countRows(t, pool, 1, "notifications")
		}
	})
}

func TestTicketRollback(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		owner, _, staff := actors(t, pool)
		// The audit entry is written last, after both the message and any alert.
		fail := "ALTER TABLE audit_log ADD CONSTRAINT reject_ticket CHECK (action NOT LIKE 'ticket.%') NOT VALID"
		restore := "ALTER TABLE audit_log DROP CONSTRAINT reject_ticket"
		if pool.SQLite() {
			fail = `CREATE TRIGGER reject_ticket BEFORE INSERT ON audit_log WHEN NEW.action LIKE 'ticket.%'
				BEGIN SELECT RAISE(ABORT,'test failure'); END`
			restore = "DROP TRIGGER reject_ticket"
		}
		exec(t, pool, fail)
		id, err := Create(ctx, pool, owner, sampleTicket())
		require.Error(t, err)
		require.Empty(t, id)
		countRows(t, pool, 0, "tickets")
		countRows(t, pool, 0, "ticket_messages")
		exec(t, pool, restore)
		id, err = Create(ctx, pool, owner, sampleTicket())
		require.NoError(t, err)
		exec(t, pool, fail)
		reply := Reply{Body: "已处理", RequestID: "one-close", Revision: 1, Close: true}
		require.Error(t, Respond(ctx, pool, staff, true, id, reply))
		checkTicket(t, pool, id, "waiting_staff", 1)
		countRows(t, pool, 0, "notifications")
		exec(t, pool, restore)
		require.NoError(t, Respond(ctx, pool, staff, true, id, reply))
		checkTicket(t, pool, id, "closed", 2)
		countRows(t, pool, 1, "notifications")
	})
}
