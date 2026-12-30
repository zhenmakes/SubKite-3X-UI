// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package db_test

import (
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/testdb"
)

func TestReviewUpgradePreservesReceipts(t *testing.T) {
	testdb.EachEmpty(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		path, dialect, previous := "migrations", goose.DialectPostgres, int64(12)
		if pool.SQLite() {
			path, dialect, previous = "sqlite", goose.DialectSQLite3, 11
		}
		p, err := goose.NewProvider(dialect, pool.DB, os.DirFS(path))
		require.NoError(t, err)
		_, err = p.UpTo(ctx, previous)
		require.NoError(t, err)
		owner := uuid.NewString()
		exec := func(q string, args ...any) {
			t.Helper()
			_, err := pool.ExecContext(ctx, q, args...)
			require.NoError(t, err)
		}
		exec("INSERT INTO users(id,email,password_hash) VALUES ($1,'user@example.test','disabled')", owner)
		exec(`INSERT INTO orders(id,owner_id,request_id,kind,plan_id,plan_name,amount_minor,currency,days,quota_bytes,status,paid_at)
    VALUES ('paid',$1,'request1','purchase','duo','原套餐',1900,'CNY',30,1073741824,'delivered',CURRENT_TIMESTAMP),
    ('problem',$1,'request2','purchase','duo','原套餐',1900,'CNY',30,1073741824,'review',CURRENT_TIMESTAMP)`, owner)
		exec(`INSERT INTO payment_events(transaction_id,order_id,amount_minor,currency,result) VALUES
    ('first','paid',1900,'CNY','applied'),('extra','paid',1900,'CNY','review'),
    ('second','problem',1000,'CNY','review'),('third','problem',500,'CNY','review')`)
		for range 2 {
			require.NoError(t, db.Migrate(ctx, pool))
			var count, paidPending, issuePending, returned, credited, legacy int
			require.NoError(t, pool.QueryRowContext(ctx, `SELECT
       (SELECT COUNT(*) FROM payment_reviews WHERE code='legacy' AND state='open' AND revision=1),
       (SELECT review_pending FROM orders WHERE id='paid' AND status='delivered'),
       (SELECT review_pending FROM orders WHERE id='problem' AND status='review'),
       (SELECT SUM(review_returned) FROM orders),
       (SELECT SUM(amount_minor) FROM payment_events WHERE result='applied'),
       (SELECT COUNT(*) FROM orders WHERE legacy_payment AND granted_at IS NULL)`).
				Scan(&count, &paidPending, &issuePending, &returned, &credited, &legacy))
			require.Equal(t, 2, legacy)
			require.Equal(t, 3, count)
			require.Equal(t, 1, paidPending)
			require.Equal(t, 2, issuePending)
			require.Zero(t, returned)
			require.Equal(t, 1900, credited)
		}
	})
}
