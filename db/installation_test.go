// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package db_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/testdb"
)

func TestSecretIsPersistent(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		type result struct {
			key []byte
			err error
		}
		const n = 6
		results := make(chan result, n)
		for range n {
			go func() {
				key, err := pool.AppSecret(ctx)
				results <- result{key, err}
			}()
		}
		var key []byte
		for range n {
			r := <-results
			require.NoError(t, r.err)
			require.Len(t, r.key, 32)
			if key == nil {
				key = r.key
			}
			require.True(t, bytes.Equal(key, r.key))
		}
		require.NoError(t, db.Migrate(ctx, pool))
		next, err := pool.AppSecret(ctx)
		require.NoError(t, err)
		require.True(t, bytes.Equal(key, next))
	})
}

func TestUpgradePreservesAdmin(t *testing.T) {
	testdb.EachEmpty(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		path, dialect, previous := "migrations", goose.DialectPostgres, int64(3)
		if pool.SQLite() {
			path, dialect, previous = "sqlite", goose.DialectSQLite3, 2
		}
		p, err := goose.NewProvider(dialect, pool.DB, os.DirFS(path))
		require.NoError(t, err)
		_, err = p.UpTo(ctx, previous)
		require.NoError(t, err)
		id := uuid.NewString()
		_, err = pool.ExecContext(ctx, `INSERT INTO users(id,email,password_hash,role,disabled_at)
VALUES ($1,'legacy@example.test','disabled','admin',CURRENT_TIMESTAMP)`, id)
		require.NoError(t, err)
		for range 2 {
			require.NoError(t, db.Migrate(ctx, pool))
			var initialized, preserved bool
			require.NoError(t, pool.QueryRowContext(ctx, `SELECT initialized,
 EXISTS (SELECT 1 FROM users WHERE id=$1 AND role='admin' AND disabled_at IS NOT NULL)
 FROM installation WHERE id=1`, id).Scan(&initialized, &preserved))
			require.True(t, initialized)
			require.True(t, preserved)
			var defaults bool
			require.NoError(t, pool.QueryRowContext(ctx, `SELECT site_name='SubKite' AND registration_enabled AND NOT smtp_enabled
                AND smtp_password IS NULL AND revision=1 FROM site_settings WHERE id=1`).Scan(&defaults))
			require.True(t, defaults)
		}
	})
}

func TestRejectUnrelatedSchema(t *testing.T) {
	testdb.EachEmpty(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		_, err := pool.ExecContext(ctx, "CREATE TABLE unrelated (id INTEGER)")
		require.NoError(t, err)
		require.ErrorContains(t, db.Migrate(ctx, pool), "empty database")
		_, err = pool.ExecContext(ctx, "CREATE TABLE goose_db_version (id INTEGER)")
		require.NoError(t, err)
		require.ErrorContains(t, db.Migrate(ctx, pool), "empty database")
	})
}
