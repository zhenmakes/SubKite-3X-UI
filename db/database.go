// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

// Package db configures the business database and its transactional job queue.
package db

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/riverqueue/river/riverdriver"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
	"github.com/riverqueue/river/riverdriver/riversqlite"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

type DB struct {
	*sql.DB
	pg         *pgxpool.Pool
	sqlitePath string
}

// Open defaults to PostgreSQL for existing deployments. An invalid selection
// never falls back to another database or creates an in-memory store.
func Open(ctx context.Context, driver, dsn string) (*DB, error) {
	if dsn == "" {
		return nil, errors.New("database configuration is required")
	}
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "", "postgres", "postgresql", "pg":
		cfg, err := pgxpool.ParseConfig(dsn)
		if err != nil {
			return nil, errors.New("invalid PostgreSQL configuration")
		}
		if cfg.ConnConfig.Database == "" || cfg.ConnConfig.Database == "template0" || cfg.ConnConfig.Database == "template1" {
			return nil, errors.New("use a dedicated PostgreSQL database")
		}
		cfg.MaxConns = 16
		cfg.ConnConfig.ConnectTimeout = 5 * time.Second
		return OpenPostgres(ctx, cfg)
	case "sqlite":
		return openSQLite(ctx, dsn)
	default:
		return nil, errors.New("DB_DRIVER must be postgres or sqlite")
	}
}

func OpenPostgres(ctx context.Context, cfg *pgxpool.Config) (*DB, error) {
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("cannot create PostgreSQL pool")
	}
	if err = pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, errors.New("cannot reach PostgreSQL database")
	}
	return &DB{DB: stdlib.OpenDBFromPool(pool), pg: pool}, nil
}

func openSQLite(ctx context.Context, name string) (*DB, error) {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".db", ".sqlite", ".sqlite3":
	default:
		return nil, errors.New("SQLite requires a dedicated .db, .sqlite or .sqlite3 file")
	}
	if strings.ContainsAny(name, "?#") || strings.Contains(name, "://") {
		return nil, errors.New("use a local SQLite file path, without URI parameters")
	}
	path, err := filepath.Abs(name)
	if err != nil {
		return nil, errors.New("invalid SQLite file path")
	}
	// Pre-create with private permissions. The parent directory must exist.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, errors.New("cannot open SQLite file, check directory and write permissions")
	}
	if err = f.Close(); err != nil {
		return nil, err
	}
	uriPath := filepath.ToSlash(path)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	uri := url.URL{Scheme: "file", Path: uriPath}
	opts := url.Values{
		"_pragma": {"busy_timeout(5000)", "foreign_keys(ON)", "journal_mode(WAL)"},
		"_txlock": {"immediate"}, "_time_format": {"sqlite"}, "_timezone": {"UTC"},
	}
	uri.RawQuery = opts.Encode()
	pool, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	// Reserve the writer at BEGIN. SQLite has no SELECT ... FOR UPDATE.
	// A single connection serializes the app and River within this process.
	pool.SetMaxOpenConns(1)
	if err = pool.PingContext(ctx); err != nil {
		pool.Close()
		return nil, errors.New("cannot initialize SQLite database")
	}
	return &DB{DB: pool, sqlitePath: path}, nil
}

func (d *DB) SQLite() bool { return d.pg == nil }
func (d *DB) DriverName() string {
	if d.SQLite() {
		return "sqlite"
	}
	return "postgres"
}
func (d *DB) RiverDriver() riverdriver.Driver[*sql.Tx] {
	if d.SQLite() {
		return riversqlite.New(d.DB)
	}
	return riverdatabasesql.NewWithPgxListener(d.DB, d.pg)
}
func (d *DB) Close() error {
	err := d.DB.Close()
	if d.pg != nil {
		d.pg.Close()
	}
	return err
}
func (d *DB) ForUpdate(query string) string {
	if d.SQLite() {
		return query
	}
	return query + " FOR UPDATE"
}

// ForShare lets buyers read the same site policy concurrently while a
// settings change must wait for in-flight orders. SQLite writes use an
// immediate transaction and need no additional row lock.
func (d *DB) ForShare(query string) string {
	if d.SQLite() {
		return query
	}
	return query + " FOR SHARE"
}

// ForNoKeyUpdate serializes changes to a row without blocking concurrent
// foreign-key checks that reference the same key.
func (d *DB) ForNoKeyUpdate(query string) string {
	if d.SQLite() {
		return query
	}
	return query + " FOR NO KEY UPDATE"
}
func (d *DB) InTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// IsUniqueViolation classifies duplicate values without parsing or exposing driver messages.
func IsUniqueViolation(err error) bool {
	var pg *pgconn.PgError
	var sq *sqlite.Error
	return errors.As(err, &pg) && pg.Code == "23505" ||
		errors.As(err, &sq) && (sq.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE || sq.Code() == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY)
}
