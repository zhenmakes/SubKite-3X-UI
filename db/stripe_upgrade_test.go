// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package db_test

import (
	"crypto/rand"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/testdb"
)

func TestStripeUpgradeAndRollbackGuard(t *testing.T) {
	testdb.EachEmpty(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		path, dialect, version := "migrations", goose.DialectPostgres, int64(21)
		if pool.SQLite() {
			path, dialect, version = "sqlite", goose.DialectSQLite3, 20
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
		exec("INSERT INTO users(id,email,password_hash) VALUES ($1,'buyer@example.test','locked')", owner)
		exec(`INSERT INTO orders(id,owner_id,request_id,kind,plan_id,plan_name,amount_minor,currency,days,quota_bytes)
 VALUES ('before',$1,'old','purchase','duo','套餐',1900,'CNY',30,1073741824)`, owner)
		exec("INSERT INTO alipay_attempts(order_id,out_trade_no,revision) VALUES ('before','original',1)")
		_, err = p.UpTo(ctx, version)
		require.NoError(t, err)
		_, err = p.Down(ctx)
		require.NoError(t, err)
		_, err = p.UpTo(ctx, version)
		require.NoError(t, err)
		var count int
		require.NoError(t, pool.QueryRowContext(ctx, `SELECT COUNT(*) FROM stripe_settings
 WHERE revision=1 AND NOT enabled AND NOT has_webhook AND credentials IS NULL
 AND NOT EXISTS (SELECT 1 FROM stripe_attempts)
 AND EXISTS (SELECT 1 FROM alipay_attempts WHERE order_id='before' AND out_trade_no='original')`).Scan(&count))
		require.Equal(t, 1, count)
		credentials := make([]byte, 48)
		_, err = rand.Read(credentials)
		require.NoError(t, err)
		exec("INSERT INTO stripe_settings(revision,enabled,credentials) VALUES(2,true,$1)", credentials)
		_, err = p.Down(ctx)
		require.ErrorContains(t, err, "restore_pre_stripe_backup")
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT COUNT(*) FROM stripe_settings WHERE enabled").Scan(&count))
		require.Equal(t, 1, count)
	})
}
