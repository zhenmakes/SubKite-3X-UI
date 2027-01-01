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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/store"
	"subkite.local/subscriptions/internal/testdb"
)

type probeSender struct {
	calls atomic.Int32
	err   error
}

func (p *probeSender) Send(context.Context, store.SiteSetting, []byte, string, string, string) error {
	p.calls.Add(1)
	return p.err
}

func queuedTest(t *testing.T, pool *db.DB, p *probeSender) *Queue {
	t.Helper()
	ctx := t.Context()
	key, err := pool.AppSecret(ctx)
	require.NoError(t, err)
	q := New(pool, key, p)
	_, err = pool.ExecContext(ctx, `UPDATE site_settings SET smtp_enabled=true,
		smtp_host='mail.example.test',smtp_from_address='admin@example.test' WHERE id=1`)
	require.NoError(t, err)
	require.NoError(t, pool.InTx(ctx, func(tx *sql.Tx) error {
		return q.Enqueue(ctx, tx, "recipient@example.test", "test", "", time.Now().Unix()+600)
	}))
	return q
}

func TestMailQueueLease(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		p := new(probeSender)
		q := queuedTest(t, pool, p)
		ctx := t.Context()
		var encrypted []byte
		var masked string
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT payload,recipient FROM mail_deliveries").Scan(&encrypted, &masked))
		require.False(t, bytes.Contains(encrypted, []byte("recipient@example.test")))
		require.Equal(t, "r***@example.test", masked)
		// An abandoned lease delays a second worker until its deadline.
		_, err := q.claim(ctx)
		require.NoError(t, err)
		ok, err := q.ProcessOne(ctx)
		require.NoError(t, err)
		require.False(t, ok)
		_, err = pool.ExecContext(ctx, "UPDATE mail_deliveries SET next_at=0")
		require.NoError(t, err)
		var wg sync.WaitGroup
		var wins atomic.Int32
		errs := make(chan error, 6)
		for range 6 {
			wg.Go(func() {
				worker := New(pool, q.key, p)
				got, err := worker.ProcessOne(ctx)
				if got {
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
		require.EqualValues(t, 1, p.calls.Load())
		var n int
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM mail_deliveries WHERE status='sent' AND payload IS NULL AND attempts=2").Scan(&n))
		require.Equal(t, 1, n)
		require.NoError(t, q.cleanup(ctx, time.Now().Add(31*24*time.Hour)))
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM mail_deliveries").Scan(&n))
		require.Zero(t, n)
	})
}

func TestMailQueueRetry(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		p := &probeSender{err: temporary}
		q := queuedTest(t, pool, p)
		for attempt, delay := range []int64{15, 60, 0} {
			start := time.Now().Unix()
			ok, err := q.ProcessOne(ctx)
			require.NoError(t, err)
			require.True(t, ok)
			var status, code string
			var next int64
			var erased bool
			require.NoError(t, pool.QueryRowContext(ctx, "SELECT status,error_code,next_at,payload IS NULL FROM mail_deliveries").Scan(&status, &code, &next, &erased))
			require.Equal(t, "smtp_temporary", code)
			require.GreaterOrEqual(t, next, start+delay)
			if attempt == 2 {
				require.Equal(t, "failed", status)
				require.True(t, erased)
			} else {
				require.Equal(t, "pending", status)
				require.False(t, erased)
			}
			ok, err = q.ProcessOne(ctx)
			require.NoError(t, err)
			require.False(t, ok)
			_, err = pool.ExecContext(ctx, "UPDATE mail_deliveries SET next_at=0")
			require.NoError(t, err)
		}
		require.EqualValues(t, 3, p.calls.Load())
	})
}

func TestMailQueueCancelsStaleMessages(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		for _, tc := range []struct{ change, code string }{
			{"UPDATE site_settings SET smtp_host='new.example.test'", "settings_changed"},
			{"UPDATE mail_deliveries SET expires_at=1 WHERE status='pending'", "expired"},
			{"UPDATE mail_deliveries SET kind='reset' WHERE status='pending'", "smtp_config"},
		} {
			p := new(probeSender)
			q := queuedTest(t, pool, p)
			_, err := pool.ExecContext(ctx, tc.change)
			require.NoError(t, err)
			ok, err := q.ProcessOne(ctx)
			require.NoError(t, err)
			require.True(t, ok)
			require.Zero(t, p.calls.Load())
			var n int
			require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM mail_deliveries WHERE error_code=$1 AND payload IS NULL", tc.code).Scan(&n))
			require.Equal(t, 1, n)
		}
	})
}
