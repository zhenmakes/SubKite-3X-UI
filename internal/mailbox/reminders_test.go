// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package mailbox

import (
	"bytes"
	"context"
	"database/sql"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/auth"
	"subkite.local/subscriptions/internal/store"
	"subkite.local/subscriptions/internal/testdb"
	"subkite.local/subscriptions/internal/tickets"
)

type reminderSink struct {
	calls             int
	to, subject, body string
	err               error
}

func (s *reminderSink) Send(_ context.Context, _ store.SiteSetting, _ []byte, to, subject, body string) error {
	s.calls++
	s.to, s.subject, s.body = to, subject, body
	return s.err
}

func pendingTicket(t *testing.T, pool *db.DB) (*Queue, *reminderSink) {
	t.Helper()
	ctx := t.Context()
	key, err := pool.AppSecret(ctx)
	require.NoError(t, err)
	sink := new(reminderSink)
	q := New(pool, key, sink)
	user, admin := uuid.NewString(), uuid.NewString()
	_, err = pool.ExecContext(ctx, `INSERT INTO users(id,email,password_hash,role,email_verified_at)
		VALUES ($1,'owner@example.test','locked','user',CURRENT_TIMESTAMP),
		($2,'agent@example.test','locked','admin',CURRENT_TIMESTAMP)`, user, admin)
	require.NoError(t, err)
	_, err = pool.ExecContext(ctx, `UPDATE site_settings SET smtp_enabled=true,
		smtp_host='mail.example.test',smtp_from_address='admin@example.test' WHERE id=1`)
	require.NoError(t, err)
	_, err = pool.ExecContext(ctx, "INSERT INTO notification_preferences(owner_id,ticket_email) VALUES($1,true)", user)
	require.NoError(t, err)
	id, err := tickets.Create(ctx, pool, user, tickets.NewTicket{Subject: "私密主题", Body: "私密正文", RequestID: "mail-create", ResourceType: "none"})
	require.NoError(t, err)
	reply := tickets.Reply{Body: "私密回复", RequestID: "mail-reply", Revision: 1}
	for range 2 {
		require.NoError(t, tickets.Respond(ctx, pool, admin, true, id, reply))
	}
	var n int
	require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM reminder_events WHERE mail_pending").Scan(&n))
	require.Equal(t, 1, n)
	return q, sink
}

func TestMailReminderPromotion(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		q, sink := pendingTicket(t, pool)
		// Missing encryption key: claiming an event and enqueuing its
		// immutable payload must roll back together.
		ok, err := New(pool, nil, sink).PromoteOne(ctx)
		require.Error(t, err)
		require.False(t, ok)
		var wg sync.WaitGroup
		var wins atomic.Int32
		errs := make(chan error, 5)
		for range 5 {
			wg.Go(func() {
				claimed, err := New(pool, q.key, sink).PromoteOne(ctx)
				if claimed {
					wins.Add(1)
				}
				errs <- err
			})
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			require.NoError(t, err)
		}
		require.EqualValues(t, 1, wins.Load())
		require.Zero(t, sink.calls)
		var recipient string
		var payload []byte
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT recipient,payload FROM mail_deliveries WHERE kind='ticket'").Scan(&recipient, &payload))
		require.Equal(t, "o***@example.test", recipient)
		require.False(t, bytes.Contains(payload, []byte("owner@example.test")))
		// A template change between attempts cannot rewrite a notification.
		sink.err = temporary
		ok, err = q.ProcessOne(ctx)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, 1, sink.calls)
		firstSubject, firstBody := sink.subject, sink.body
		require.NoError(t, pool.InTx(ctx, func(tx *sql.Tx) error {
			return SaveTemplate(ctx, tx, Template{"ticket", "新模板", "新模板 {{detail}}"}, 1)
		}))
		_, err = pool.ExecContext(ctx, "UPDATE mail_deliveries SET next_at=0")
		require.NoError(t, err)
		sink.err = nil
		ok, err = q.ProcessOne(ctx)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, 2, sink.calls)
		require.Equal(t, firstSubject, sink.subject)
		require.Equal(t, firstBody, sink.body)
		require.Equal(t, "owner@example.test", sink.to)
		require.Contains(t, sink.subject, "工单")
		require.Contains(t, sink.body, "客服已回复")
		for _, private := range []string{"私密", "新模板", "{{detail}}", "agent@example.test"} {
			require.False(t, strings.Contains(sink.subject+sink.body, private))
		}
		ok, err = q.ProcessOne(ctx)
		require.NoError(t, err)
		require.False(t, ok)
		ok, err = q.PromoteOne(ctx)
		require.NoError(t, err)
		require.False(t, ok)
	})
}

func TestMailCodesPrecedePendingReminders(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		q, sink := pendingTicket(t, pool)
		ok, err := q.PromoteOne(ctx)
		require.NoError(t, err)
		require.True(t, ok)
		_, err = pool.ExecContext(ctx, "UPDATE mail_deliveries SET next_at=0")
		require.NoError(t, err)
		_, err = pool.ExecContext(ctx, "UPDATE site_settings SET password_recovery=true WHERE id=1")
		require.NoError(t, err)
		r := httptest.NewRequestWithContext(ctx, "POST", "/", nil)
		require.NoError(t, auth.New(pool, false).RequestCode(r, "owner@example.test", "reset", q.key, q.Enqueue))
		for i, want := range []string{"重置密码验证码", "工单"} {
			processed, err := q.ProcessOne(ctx)
			require.NoError(t, err)
			require.True(t, processed)
			require.Equal(t, i+1, sink.calls)
			require.Contains(t, sink.subject, want)
		}
	})
}

func TestMailReminderStopsAfterOptOut(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		q, sink := pendingTicket(t, pool)
		ok, err := q.PromoteOne(ctx)
		require.NoError(t, err)
		require.True(t, ok)
		sink.err = temporary
		ok, err = q.ProcessOne(ctx)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, 1, sink.calls)
		_, err = pool.ExecContext(ctx, "UPDATE notification_preferences SET ticket_email=false")
		require.NoError(t, err)
		_, err = pool.ExecContext(ctx, "UPDATE mail_deliveries SET next_at=0")
		require.NoError(t, err)
		sink.err = nil
		ok, err = q.ProcessOne(ctx)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, 1, sink.calls)
		var status string
		var erased bool
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT status,payload IS NULL FROM mail_deliveries").Scan(&status, &erased))
		require.Equal(t, "cancelled", status)
		require.True(t, erased)
	})
}

func TestMailReminderSkipsChangedAccount(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		q, sink := pendingTicket(t, pool)
		_, err := pool.ExecContext(ctx, "UPDATE users SET email='other@example.test' WHERE role='user'")
		require.NoError(t, err)
		ok, err := q.PromoteOne(ctx)
		require.NoError(t, err)
		require.True(t, ok)
		ok, err = q.PromoteOne(ctx)
		require.NoError(t, err)
		require.False(t, ok)
		var n int
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM mail_deliveries").Scan(&n))
		require.Zero(t, n)
		require.Zero(t, sink.calls)
	})
}
