// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package db_test

import (
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/testdb"
)

func TestUpgradePreservesLines(t *testing.T) {
	testdb.EachEmpty(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		path, dialect, previous := "migrations", goose.DialectPostgres, int64(6)
		if pool.SQLite() {
			path, dialect, previous = "sqlite", goose.DialectSQLite3, 5
		}
		p, err := goose.NewProvider(dialect, pool.DB, os.DirFS(path))
		require.NoError(t, err)
		_, err = p.UpTo(ctx, previous)
		require.NoError(t, err)

		exec := func(query string, args ...any) {
			t.Helper()
			_, err := pool.ExecContext(ctx, query, args...)
			require.NoError(t, err)
		}
		owner := uuid.NewString()
		expiry := time.Date(2030, 2, 1, 12, 0, 0, 123456000, time.UTC)
		exec(`INSERT INTO users(id,email,password_hash) VALUES ($1,'legacy@example.test','disabled')`, owner)
		exec(`INSERT INTO plans(id,name,price_minor,currency,days,quota_bytes,topup_minor,topup_bytes,active,revision)
            VALUES ('legacy','旧套餐',2900,'CNY',30,8589934592,500,1073741824,false,7)`)
		// A partial renewal must not rewrite the earlier purchase's ready lines.
		exec(`INSERT INTO subscriptions(id,owner_id,plan_id,plan_name,quota_bytes,version,delivered_version,jp,us)
            VALUES ('sub',$1,'legacy','旧套餐',17179869184,2,1,'failed','ready')`, owner)
		exec(`INSERT INTO orders(id,owner_id,request_id,kind,plan_id,plan_name,amount_minor,currency,days,
            quota_bytes,subscription_id,status,jp,us) VALUES
            ('first',$1,'r1','purchase','legacy','旧套餐',2900,'CNY',30,8589934592,'sub','delivered','ready','ready'),
            ('renew',$1,'r2','renew','legacy','旧套餐',2900,'CNY',30,8589934592,'sub','partial','failed','ready'),
            ('new',$1,'r3','purchase','duo','双线畅享',1900,'CNY',30,107374182400,NULL,'pending','pending','pending')`, owner)
		exec(`INSERT INTO demo_bindings(subscriber,line,version,quota_bytes,expires_at) VALUES
            ('sub','JP',1,8589934592,$1), ('sub','US',2,17179869184,NULL)`, expiry)

		for range 2 {
			require.NoError(t, db.Migrate(ctx, pool))
			var first, renewal, pending, sub string
			require.NoError(t, pool.QueryRowContext(ctx, `SELECT
                (SELECT line_snapshot FROM orders WHERE id='first' AND status='delivered'),
                (SELECT line_snapshot FROM orders WHERE id='renew' AND status='partial'),
                (SELECT line_snapshot FROM orders WHERE id='new' AND status='pending'),
                (SELECT line_snapshot FROM subscriptions WHERE id='sub' AND version=2 AND delivered_version=1)`).
				Scan(&first, &renewal, &pending, &sub))
			require.JSONEq(t, `[{"code":"JP","name":"日本","status":"ready"},{"code":"US","name":"美国","status":"ready"}]`, first)
			require.JSONEq(t, `[{"code":"JP","name":"日本","status":"failed"},{"code":"US","name":"美国","status":"ready"}]`, renewal)
			require.JSONEq(t, `[{"code":"JP","name":"日本","status":"pending"},{"code":"US","name":"美国","status":"pending"}]`, pending)
			require.JSONEq(t, renewal, sub)

			// The default and unpublished custom plans both had JP before US.
			for _, plan := range []struct {
				id       string
				revision int
				active   bool
			}{{"duo", 1, true}, {"legacy", 7, false}} {
				var count int
				var firstCode, secondCode string
				require.NoError(t, pool.QueryRowContext(ctx, `SELECT COUNT(*),
                    MAX(CASE WHEN pl.position=1 THEN l.code END), MAX(CASE WHEN pl.position=2 THEN l.code END)
                    FROM plans p JOIN plan_lines pl ON p.id=pl.plan_id JOIN service_lines l ON l.code=pl.line_code
                    WHERE p.id=$1 AND p.revision=$2 AND p.active=$3 AND l.enabled
                        AND l.panel_id IS NULL AND l.inbound_id IS NULL`, plan.id, plan.revision, plan.active).
					Scan(&count, &firstCode, &secondCode))
				require.Equal(t, 2, count)
				require.Equal(t, "JP", firstCode)
				require.Equal(t, "US", secondCode)
			}
			var preserved time.Time
			require.NoError(t, pool.QueryRowContext(ctx, `SELECT expires_at FROM demo_bindings
                WHERE subscriber='sub' AND line='JP' AND version=1 AND quota_bytes=8589934592`).Scan(&preserved))
			require.True(t, expiry.Equal(preserved))
			var prepared bool
			require.NoError(t, pool.QueryRowContext(ctx, `SELECT expires_at IS NULL FROM demo_bindings
                WHERE subscriber='sub' AND line='US' AND version=2 AND quota_bytes=17179869184`).Scan(&prepared))
			require.True(t, prepared)
		}
		// The original constraint only allowed the two legacy codes.
		exec(`INSERT INTO demo_bindings(subscriber,line,version,quota_bytes) VALUES ('another','QA',1,4294967296)`)
	})
}

func TestLinesDowngradeGuard(t *testing.T) {
	testdb.EachEmpty(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		path, dialect, version := "migrations", goose.DialectPostgres, int64(7)
		if pool.SQLite() {
			path, dialect, version = "sqlite", goose.DialectSQLite3, 6
		}
		p, err := goose.NewProvider(dialect, pool.DB, os.DirFS(path))
		require.NoError(t, err)
		_, err = p.UpTo(ctx, version)
		require.NoError(t, err)
		_, err = p.Down(ctx)
		require.NoError(t, err)
		_, err = p.UpTo(ctx, version)
		require.NoError(t, err)
		_, err = pool.ExecContext(ctx, "INSERT INTO service_lines(code,name) VALUES ('EX','演示')")
		require.NoError(t, err)
		_, err = p.Down(ctx)
		require.Error(t, err)
		var name string
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT name FROM service_lines WHERE code='EX'").Scan(&name))
		require.Equal(t, "演示", name)
	})
}
