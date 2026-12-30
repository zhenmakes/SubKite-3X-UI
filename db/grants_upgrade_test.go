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

func TestGrantUpgradeAndRollbackGuard(t *testing.T) {
	testdb.EachEmpty(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		path, dialect, version := "migrations", goose.DialectPostgres, int64(19)
		if pool.SQLite() {
			path, dialect, version = "sqlite", goose.DialectSQLite3, 18
		}
		p, err := goose.NewProvider(dialect, pool.DB, os.DirFS(path))
		require.NoError(t, err)
		_, err = p.UpTo(ctx, version-1)
		require.NoError(t, err)
		exec := func(query string, args ...any) {
			t.Helper()
			_, err := pool.ExecContext(ctx, query, args...)
			require.NoError(t, err)
		}
		owner := uuid.NewString()
		exec("INSERT INTO users(id,email,password_hash) VALUES ($1,'recipient@example.test','locked')", owner)
		exec("INSERT INTO orders(id,owner_id,request_id,kind,plan_id,plan_name,amount_minor,currency,days,quota_bytes) "+
			"VALUES ('waiting',$1,'request1','purchase','duo','套餐',1900,'CNY',30,1073741824)", owner)
		_, err = p.UpTo(ctx, version)
		require.NoError(t, err)
		_, err = p.Down(ctx)
		require.NoError(t, err)
		_, err = p.UpTo(ctx, version)
		require.NoError(t, err)
		block := func() {
			t.Helper()
			_, err := p.DownTo(ctx, version-1)
			require.ErrorContains(t, err, "restore_pre_grant_backup")
		}
		exec("UPDATE orders SET granted_at=CURRENT_TIMESTAMP WHERE id='waiting'")
		block()
		require.NoError(t, db.Migrate(ctx, pool))
		var gifts int
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT COUNT(*) FROM orders WHERE granted_at IS NOT NULL AND paid_at IS NULL AND NOT legacy_payment").Scan(&gifts))
		require.Equal(t, 1, gifts)
		// Isolate the second guard in this disposable database.
		exec("UPDATE orders SET granted_at=NULL WHERE id='waiting'")
		exec("INSERT INTO payment_events(transaction_id,order_id,amount_minor,currency,result) VALUES ('new','waiting',1900,'CNY','applied')")
		block()
	})
}
