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
	"time"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/testdb"
)

func TestSessionUpgrade(t *testing.T) {
	testdb.EachEmpty(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		path, dialect, previous := "migrations", goose.DialectPostgres, int64(8)
		if pool.SQLite() {
			path, dialect, previous = "sqlite", goose.DialectSQLite3, 7
		}
		p, err := goose.NewProvider(dialect, pool.DB, os.DirFS(path))
		require.NoError(t, err)
		_, err = p.UpTo(ctx, previous)
		require.NoError(t, err)
		owner := uuid.NewString()
		_, err = pool.ExecContext(ctx, "INSERT INTO users(id,email,password_hash) VALUES ($1,'user@example.test','disabled')", owner)
		require.NoError(t, err)
		first, second := make([]byte, 32), make([]byte, 32)
		rand.Read(first)
		rand.Read(second)
		expires := time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond)
		_, err = pool.ExecContext(ctx, "INSERT INTO auth_sessions(token_hash,user_id,expires_at) VALUES ($1,$2,$3),($4,$2,$3)", first, owner, expires, second)
		require.NoError(t, err)
		read := func(hash []byte) string {
			t.Helper()
			var id, device string
			var deadline time.Time
			require.NoError(t, pool.QueryRowContext(ctx, "SELECT public_id,device,expires_at FROM auth_sessions WHERE token_hash=$1 AND user_id=$2", hash, owner).Scan(&id, &device, &deadline))
			require.True(t, expires.Equal(deadline))
			require.Regexp(t, "^[0-9a-f]{32}$", id)
			require.Equal(t, "未知设备", device)
			return id
		}
		require.NoError(t, db.Migrate(ctx, pool))
		a, b := read(first), read(second)
		require.NotEqual(t, a, b)
		require.NoError(t, db.Migrate(ctx, pool))
		require.Equal(t, a, read(first))
		require.Equal(t, b, read(second))
		_, err = pool.ExecContext(ctx, "UPDATE users SET password_hash='new' WHERE id=$1", owner)
		require.NoError(t, err)
		var n int
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT COUNT(*) FROM auth_sessions WHERE user_id=$1", owner).Scan(&n))
		require.Zero(t, n)
	})
}
