// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/gofrs/flock"
	"github.com/pressly/goose/v3"
	"github.com/riverqueue/river/rivermigrate"
)

//go:embed migrations/*.sql sqlite/*.sql
var migrations embed.FS

// Migrate serializes both migration histories across CLI, API and worker
// processes. Lock ownership is released even if the process dies.
func Migrate(ctx context.Context, pool *DB) error {
	if pool.SQLite() {
		// Keep the lock file in the same volume. Removing it during a handoff
		// would let a new process take a lock on a different inode.
		lock := flock.New(pool.sqlitePath + "-migrate.lock")
		locked, err := lock.TryLockContext(ctx, 100*time.Millisecond)
		if err != nil {
			return fmt.Errorf("SQLite migration lock: %w", err)
		}
		if !locked {
			return fmt.Errorf("SQLite migration lock unavailable")
		}
		defer lock.Close()
		return migrate(ctx, pool)
	}
	// Reserve one connection for the transaction-scoped advisory lock.
	// Goose and River use their own transactions on the remaining pool.
	return pool.InTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('subkite:migrate'),hashtext(current_schema()))`); err != nil {
			return fmt.Errorf("PostgreSQL migration lock: %w", err)
		}
		return migrate(ctx, pool)
	})
}

// A newly configured database must be empty or contain a previous SubKite
// schema. In particular, never adopt a different application's Goose history.
func checkSchema(ctx context.Context, pool *DB) error {
	query := `SELECT table_name FROM information_schema.tables
 WHERE table_schema=current_schema() AND table_type='BASE TABLE'`
	if pool.SQLite() {
		query = `SELECT name FROM sqlite_schema WHERE type='table' AND name NOT LIKE 'sqlite_%'`
	}
	rows, err := pool.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()
	tables := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		tables[name] = true
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if len(tables) == 0 || (tables["goose_db_version"] && (len(tables) == 1 || (tables["users"] && tables["auth_sessions"]))) {
		return nil
	}
	return errors.New("expected an empty database or existing SubKite schema")
}

func migrate(ctx context.Context, pool *DB) error {
	if err := checkSchema(ctx, pool); err != nil {
		return err
	}
	path, dialect := "migrations", goose.DialectPostgres
	if pool.SQLite() {
		path, dialect = "sqlite", goose.DialectSQLite3
	}
	files, err := fs.Sub(migrations, path)
	if err != nil {
		return err
	}
	p, err := goose.NewProvider(dialect, pool.DB, files)
	if err != nil {
		return err
	}
	if _, err = p.Up(ctx); err != nil {
		return fmt.Errorf("business migrations: %w", err)
	}
	migrator, err := rivermigrate.New(pool.RiverDriver(), nil)
	if err != nil {
		return err
	}
	if _, err = migrator.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		return fmt.Errorf("queue migrations: %w", err)
	}
	return nil
}
