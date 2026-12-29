// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

// Package testdb owns disposable schemas and files for integration tests.
package testdb

import (
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
)

func Each(t *testing.T, test func(*testing.T, *db.DB)) {
	t.Helper()
	EachEmpty(t, func(t *testing.T, pool *db.DB) {
		migrateTwice(t, pool)
		test(t, pool)
	})
}

// EachEmpty provides the same isolation for tests which control migration versions.
func EachEmpty(t *testing.T, test func(*testing.T, *db.DB)) {
	t.Helper()
	t.Run("SQLite", func(t *testing.T) {
		pool, err := db.Open(t.Context(), "sqlite", filepath.Join(t.TempDir(), "local test.db"))
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, pool.Close()) })
		test(t, pool)
	})
	t.Run("PostgreSQL", func(t *testing.T) {
		dsn := os.Getenv("SUBKITE_TEST_DATABASE_URL")
		if dsn == "" {
			t.Skip("set SUBKITE_TEST_DATABASE_URL for PostgreSQL")
		}
		cfg, err := pgxpool.ParseConfig(dsn)
		if err != nil || cfg.ConnConfig.Database != "subkite_test" {
			t.Fatal("expected dedicated subkite_test")
		}
		name := "subkite_test_" + strings.ToLower(rand.Text())
		schema := pgx.Identifier{name}.Sanitize()
		cfg.ConnConfig.RuntimeParams["search_path"] = name
		cfg.MaxConns = 12
		pool, err := db.OpenPostgres(t.Context(), cfg)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, pool.Close()) })
		_, err = pool.ExecContext(t.Context(), "CREATE SCHEMA "+schema)
		require.NoError(t, err)
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_, err := pool.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE")
			require.NoError(t, err)
		})
		test(t, pool)
	})
}

func migrateTwice(t *testing.T, pool *db.DB) {
	t.Helper()
	for range 2 {
		require.NoError(t, db.Migrate(t.Context(), pool))
	}
}
