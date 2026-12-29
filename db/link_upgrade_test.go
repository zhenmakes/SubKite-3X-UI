// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package db_test

import (
	"bytes"
	"crypto/rand"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/testdb"
)

func TestLinkUpgradePreservesSubscriptions(t *testing.T) {
	testdb.EachEmpty(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		path, dialect, previous := "migrations", goose.DialectPostgres, int64(14)
		if pool.SQLite() {
			path, dialect, previous = "sqlite", goose.DialectSQLite3, 13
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
		digest := make([]byte, 32)
		rand.Read(digest)
		lines := `[{"code":"JP","name":"日本","status":"ready"}]`
		usage := `[{"code":"JP","bytes":"12345"}]`
		exec("INSERT INTO users(id,email,password_hash) VALUES ($1,'legacy@example.test','disabled')", owner)
		exec(`INSERT INTO subscriptions(id,owner_id,plan_id,plan_name,quota_bytes,used_bytes,expires_at,
			version,delivered_version,paused,line_snapshot,usage_snapshot,usage_at,usage_checked_at,link_hash)
			VALUES ('linked',$1,'duo','原套餐',8589934592,12345,$2,3,3,false,$3,$4,$5,$5,$6),
			       ('plain',$1,'duo','原套餐',8589934592,12345,$2,3,3,true,$3,$4,$5,$5,NULL)`,
			owner, expiry, lines, usage, expiry.Add(-time.Hour), digest)
		exec(`INSERT INTO orders(id,owner_id,request_id,kind,plan_id,plan_name,amount_minor,currency,days,
			quota_bytes,subscription_id,status,paid_at,line_snapshot)
			VALUES ('paid',$1,'request1','purchase','duo','原套餐',1900,'CNY',30,8589934592,
				'linked','delivered',CURRENT_TIMESTAMP,$2)`, owner, lines)
		exec(`INSERT INTO entitlements(order_id,subscription_id,version,quota_bytes,expires_at)
			VALUES ('paid','linked',3,8589934592,$1)`, expiry)

		check := func(id string, expected []byte, revision int64, paused bool) {
			t.Helper()
			var hash []byte
			var gotRevision int64
			var expires, observed time.Time
			require.NoError(t, pool.QueryRowContext(ctx, `SELECT link_hash,link_revision,expires_at,usage_at
				FROM subscriptions WHERE id=$1 AND owner_id=$2 AND paused=$3 AND plan_id='duo' AND plan_name='原套餐'
				AND quota_bytes=8589934592 AND used_bytes=12345 AND version=3 AND delivered_version=3
				AND line_snapshot=$4 AND usage_snapshot=$5 AND usage_checked_at=usage_at AND NOT usage_review`,
				id, owner, paused, lines, usage).Scan(&hash, &gotRevision, &expires, &observed))
			require.Equal(t, revision, gotRevision)
			require.Equal(t, expected == nil, hash == nil)
			require.True(t, bytes.Equal(expected, hash), "download digest changed during upgrade")
			require.True(t, expiry.Equal(expires))
			require.True(t, expiry.Add(-time.Hour).Equal(observed))
		}
		for range 2 {
			require.NoError(t, db.Migrate(ctx, pool))
			check("linked", digest, 1, false)
			check("plain", nil, 0, true)
			var deadline time.Time
			require.NoError(t, pool.QueryRowContext(ctx, `SELECT expires_at FROM entitlements
				WHERE order_id='paid' AND subscription_id='linked' AND version=3 AND quota_bytes=8589934592`).Scan(&deadline))
			require.True(t, expiry.Equal(deadline))
		}
		// A restart after revocation must not reset the retained revision.
		exec("UPDATE subscriptions SET link_hash=NULL WHERE id='linked'")
		require.NoError(t, db.Migrate(ctx, pool))
		check("linked", nil, 1, false)
		check("plain", nil, 0, true)
	})
}
