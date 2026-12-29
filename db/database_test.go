// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package db_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
)

func TestDatabaseSelection(t *testing.T) {
	ctx := t.Context()
	for _, tc := range []struct{ driver, dsn string }{
		{"", ""}, {"mysql", "unsupported"}, {"sqlite", ":memory:"},
		{"sqlite", "postgres://localhost/subkite.db"}, {"sqlite", "broken.db?mode=memory"},
		{"postgres", "postgres://localhost/template1"},
	} {
		pool, err := db.Open(ctx, tc.driver, tc.dsn)
		require.Error(t, err)
		require.Nil(t, pool)
	}
	path := filepath.Join(t.TempDir(), "订阅 local.db")
	pool, err := db.Open(ctx, "sqlite", path)
	require.NoError(t, err)
	defer pool.Close()
	require.Equal(t, "sqlite", pool.DriverName())
	require.NoError(t, db.Migrate(ctx, pool))
	var fk int
	var mode string
	require.NoError(t, pool.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk))
	require.Equal(t, 1, fk)
	require.NoError(t, pool.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode))
	require.Equal(t, "wal", mode)
	_, err = pool.ExecContext(ctx, "INSERT INTO delivery_tasks(order_id) VALUES ('missing-order')")
	require.Error(t, err)
}
