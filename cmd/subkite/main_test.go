// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
)

func demoFile(t *testing.T) *db.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "demo.db")
	key := make([]byte, 32)
	rand.Read(key)
	for _, name := range []string{"DB_DRIVER", "DB_NAME", "DB_HOST", "SQLITE_PATH", "APP_SECRET", "APP_URL", "APP_PORT", "SETUP_TOKEN", "SUBKITE_LOCAL_PROXY"} {
		t.Setenv(name, "")
	}
	t.Setenv("SUBKITE_MODE", "demo")
	t.Setenv("SUBKITE_DB_DRIVER", "sqlite")
	t.Setenv("SUBKITE_DATABASE_URL", path)
	t.Setenv("SUBKITE_PAYMENT_KEY", hex.EncodeToString(key))
	t.Setenv("SUBKITE_PUBLIC_URL", "http://localhost")
	t.Setenv("SUBKITE_ADDR", "127.0.0.1:0")
	pool, err := db.Open(t.Context(), "sqlite", path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	return pool
}

func TestAutomaticMigration(t *testing.T) {
	for _, command := range []string{"all", "api", "worker"} {
		t.Run(command, func(t *testing.T) {
			pool := demoFile(t)
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			// Observe the application creating both sets of tables on a fresh file.
			done := make(chan error, 1)
			go func() { done <- run(ctx, []string{command}) }()
			defer func() {
				cancel()
				require.NoError(t, <-done)
			}()
			require.Eventually(t, func() bool {
				var count int
				err := pool.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN ('plans','river_job')`).Scan(&count)
				return err == nil && count == 2
			}, 6*time.Second, 50*time.Millisecond)
			// A second migrator must wait for the first to release the file
			// lock, even if River has already created its first table.
			require.NoError(t, db.Migrate(ctx, pool))
			_, err := pool.ExecContext(t.Context(), "UPDATE plans SET name='kept' WHERE id='duo'")
			require.NoError(t, err)
			// Maintenance mode is still available without running an HTTP service.
			require.NoError(t, run(ctx, []string{"migrate"}))
			var name string
			require.NoError(t, pool.QueryRowContext(t.Context(), "SELECT name FROM plans WHERE id='duo'").Scan(&name))
			require.Equal(t, "kept", name)
		})
	}
}

func TestMigrationFailureStopsStartup(t *testing.T) {
	for _, command := range []string{"all", "api", "worker"} {
		t.Run(command, func(t *testing.T) {
			pool := demoFile(t)
			_, err := pool.ExecContext(t.Context(), "CREATE TABLE users (existing TEXT)")
			require.NoError(t, err)
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			require.ErrorContains(t, run(ctx, []string{command}), "startup migration failed")
			var count int
			require.NoError(t, pool.QueryRowContext(t.Context(), "SELECT count(*) FROM sqlite_schema WHERE name='river_job'").Scan(&count))
			require.Zero(t, count)
		})
	}
}
