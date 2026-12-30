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

func TestAlipayUpgradeAndRollbackGuard(t *testing.T) {
	testdb.EachEmpty(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		path, dialect, version := "migrations", goose.DialectPostgres, int64(20)
		if pool.SQLite() {
			path, dialect, version = "sqlite", goose.DialectSQLite3, 19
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
		exec(`INSERT INTO orders(id,owner_id,request_id,kind,plan_id,plan_name,amount_minor,currency,days,quota_bytes)
			VALUES ('waiting',$1,'request1','purchase','duo','套餐',1900,'CNY',30,1073741824),
			       ('gift',$1,'request2','purchase','duo','套餐',1900,'CNY',30,1073741824)`, owner)
		exec("UPDATE orders SET granted_at=CURRENT_TIMESTAMP WHERE id='gift'")

		_, err = p.UpTo(ctx, version)
		require.NoError(t, err)
		_, err = p.Down(ctx)
		require.NoError(t, err)
		_, err = p.UpTo(ctx, version)
		require.NoError(t, err)
		var count int
		require.NoError(t, pool.QueryRowContext(ctx, `SELECT COUNT(*) FROM alipay_settings
			WHERE revision=1 AND NOT enabled AND credentials IS NULL
			AND NOT EXISTS (SELECT 1 FROM alipay_attempts)`).Scan(&count))
		require.Equal(t, 1, count)

		credentials := make([]byte, 64)
		rand.Read(credentials)
		exec("INSERT INTO alipay_settings(revision,enabled,app_id,seller_id,credentials) VALUES (2,true,'1','2',$1)", credentials)
		_, err = p.Down(ctx)
		require.ErrorContains(t, err, "restore_pre_alipay_backup")
		exec("INSERT INTO alipay_attempts(order_id,out_trade_no,revision) VALUES ('waiting','SK123',2)")
		for _, values := range []string{"('waiting','SK456',2)", "('gift','SK123',2)", "('gift','SK456',3)", "('unknown','SK456',2)"} {
			_, err := pool.ExecContext(ctx, "INSERT INTO alipay_attempts(order_id,out_trade_no,revision) VALUES "+values)
			require.Error(t, err)
		}
		for range 2 {
			require.NoError(t, db.Migrate(ctx, pool))
			require.NoError(t, pool.QueryRowContext(ctx, `SELECT COUNT(*) FROM alipay_attempts a
				JOIN alipay_settings s ON s.revision=a.revision JOIN orders o ON o.id=a.order_id
				WHERE a.out_trade_no='SK123' AND s.credentials=$1 AND s.enabled AND o.status='pending' AND o.amount_minor=1900
				AND EXISTS (SELECT 1 FROM orders WHERE id='gift' AND granted_at IS NOT NULL AND paid_at IS NULL)`, credentials).Scan(&count))
			require.Equal(t, 1, count)
		}
	})
}
