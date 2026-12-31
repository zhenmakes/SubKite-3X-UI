// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package db_test

import (
	"os"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/testdb"
)

func TestPaymentEnvironmentUpgrade(t *testing.T) {
	testdb.EachEmpty(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		path, dialect, version := "migrations", goose.DialectPostgres, int64(22)
		if pool.SQLite() {
			path, dialect, version = "sqlite", goose.DialectSQLite3, 21
		}
		p, err := goose.NewProvider(dialect, pool.DB, os.DirFS(path))
		require.NoError(t, err)
		_, err = p.UpTo(ctx, version-1)
		require.NoError(t, err)
		exec := func(query string) {
			t.Helper()
			_, err := pool.ExecContext(ctx, query)
			require.NoError(t, err)
		}
		exec("INSERT INTO users(id,email,password_hash) VALUES ('87dfd672-52c0-487a-843a-8875529514ab','user@example.test','locked')")
		exec(`INSERT INTO orders(id,owner_id,request_id,kind,plan_id,plan_name,amount_minor,currency,days,quota_bytes)
		 VALUES ('a','87dfd672-52c0-487a-843a-8875529514ab','first','purchase','duo','套餐',1900,'CNY',30,1073741824),
		        ('b','87dfd672-52c0-487a-843a-8875529514ab','second','purchase','duo','套餐',1900,'CNY',30,1073741824)`)
		exec("INSERT INTO alipay_attempts(order_id,out_trade_no,revision) VALUES ('a','original',1)")
		exec("INSERT INTO stripe_attempts(order_id,request_id,revision) VALUES ('b','original',1)")
		_, err = p.UpTo(ctx, version)
		require.NoError(t, err)
		_, err = p.Down(ctx)
		require.NoError(t, err)
		_, err = p.UpTo(ctx, version)
		require.NoError(t, err)
		exec("INSERT INTO stripe_settings(revision,sandbox) VALUES (2,false)")
		_, err = p.Down(ctx)
		require.ErrorContains(t, err, "restore_pre_environment_backup")
		var count int
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM payment_sources WHERE sandbox").Scan(&count))
		require.Equal(t, 2, count)
		_, err = p.UpTo(ctx, version+1)
		require.NoError(t, err)
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM payment_sources WHERE sandbox").Scan(&count))
		require.Equal(t, 2, count)
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM epusdt_settings WHERE enabled").Scan(&count))
		require.Zero(t, count)
		_, err = p.Down(ctx)
		require.NoError(t, err)
		_, err = p.UpTo(ctx, version+1)
		require.NoError(t, err)
		exec("INSERT INTO epusdt_settings(revision) VALUES (2)")
		_, err = p.Down(ctx)
		require.ErrorContains(t, err, "restore_pre_epusdt_backup")

		// Old orders (including manually approved test clients) remain
		// outside automatic delivery regardless of future panel settings.
		exec("UPDATE orders SET xui_delivery=true WHERE id='b'")
		_, err = p.UpTo(ctx, version+2)
		require.NoError(t, err)
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM orders WHERE NOT auto_delivery AND auto_panel_id=''").Scan(&count))
		require.Equal(t, 2, count)
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM orders WHERE xui_delivery").Scan(&count))
		require.Equal(t, 1, count)
		_, err = p.Down(ctx)
		require.NoError(t, err)
		_, err = p.UpTo(ctx, version+2)
		require.NoError(t, err)
		exec("UPDATE plans SET auto_delivery=true WHERE id='duo'")
		_, err = p.Down(ctx)
		require.ErrorContains(t, err, "restore_pre_auto_delivery_backup")

		_, err = p.UpTo(ctx, version+3)
		require.NoError(t, err)
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM orders WHERE days=30 AND months=0").Scan(&count))
		require.Equal(t, 2, count)
		_, err = p.Down(ctx)
		require.NoError(t, err)
		_, err = p.UpTo(ctx, version+3)
		require.NoError(t, err)
		exec("UPDATE orders SET days=0,months=3 WHERE id='a'")
		_, err = p.Down(ctx)
		require.ErrorContains(t, err, "restore_pre_billing_periods_backup")
	})
}
