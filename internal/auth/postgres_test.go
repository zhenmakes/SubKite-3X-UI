// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Each test owns a new schema with no public fallback, independent of the API
// test suite which might be migrating the same disposable database in parallel.
func testDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("SUBKITE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SUBKITE_TEST_DATABASE_URL to an isolated subkite_test database")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil || cfg.ConnConfig.Database != "subkite_test" {
		t.Fatal("auth integration suite requires the subkite_test database")
	}
	var suffix [8]byte
	rand.Read(suffix[:])
	name := "auth_test_" + hex.EncodeToString(suffix[:])
	schema := pgx.Identifier{name}.Sanitize()
	cfg.ConnConfig.RuntimeParams["search_path"] = name
	cfg.MaxConns = 2
	cfg.MinConns = 0
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("cannot initialize test database")
	}
	t.Cleanup(pool.Close)
	if _, err = pool.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal("could not create isolated auth schema on subkite_test")
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := pool.Exec(cleanup, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("could not clean up temporary schema %s", name)
		}
	})
	migration, err := os.ReadFile("../../db/migrations/00001_auth.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, found := strings.Cut(string(migration), "-- +goose Down")
	if !found {
		t.Fatal("missing migration boundary")
	}
	if _, err = pool.Exec(ctx, up); err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestAccountSessionLifecycle(t *testing.T) {
	pool := testDatabase(t)
	ctx := t.Context()
	s := New(pool, false)
	const email = "owner@example.test"
	const password = "correct demo pass"
	w := httptest.NewRecorder()
	register := httptest.NewRequest(http.MethodPost, "/api/register", nil)
	user, err := s.Register(w, register, " OWNER@EXAMPLE.TEST ", password)
	if err != nil || user.Email != email || user.Role != "user" || user.ID == "" {
		t.Fatalf("register: %v", err)
	}
	first := requestWithCookie(w.Result().Cookies()[0].Value)
	if got, err := s.Current(first); err != nil || got != user {
		t.Fatalf("auto-login: %v", err)
	}
	var hashed bool
	err = pool.QueryRow(ctx, `SELECT u.password_hash <> $1 AND octet_length(s.token_hash) = 32
        FROM users u JOIN auth_sessions s ON u.id=s.user_id WHERE u.id=$2`, password, user.ID).Scan(&hashed)
	if err != nil || !hashed {
		t.Fatal("password/session not stored as digests")
	}
	if _, err := s.Register(httptest.NewRecorder(), register, email, password); err != ErrConflict {
		t.Fatal("canonicalized duplicate email should conflict")
	}
	if err := s.EnsureAdmin(ctx, email, password); err != ErrConflict {
		t.Fatal("bootstrap elevated an existing account")
	}
	if _, err := s.Login(httptest.NewRecorder(), register, email, "wrong demo pass"); err != ErrUnauthorized {
		t.Fatal("invalid password accepted")
	}
	if err := s.CheckPassword(ctx, user.ID, password); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckPassword(ctx, user.ID, "wrong demo pass"); err != ErrUnauthorized {
		t.Fatal("invalid confirmation accepted")
	}
	w = httptest.NewRecorder()
	login, err := s.Login(w, first, email, password)
	if err != nil || login != user {
		t.Fatalf("login: %v", err)
	}
	second := requestWithCookie(w.Result().Cookies()[0].Value)
	if _, err = s.Current(first); err != ErrUnauthorized {
		t.Fatal("previous cookie still active")
	}
	if got, err := s.Current(second); err != nil || got != user {
		t.Fatalf("session: %v", err)
	}
	if err = s.Logout(httptest.NewRecorder(), second); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Current(second); err != ErrUnauthorized {
		t.Fatal("logged out cookie still active")
	}

	w = httptest.NewRecorder()
	if _, err = s.Login(w, register, email, password); err != nil {
		t.Fatal(err)
	}
	third := requestWithCookie(w.Result().Cookies()[0].Value)
	if _, err = pool.Exec(ctx, "UPDATE users SET disabled_at=now() WHERE id=$1", user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Current(third); err != ErrUnauthorized {
		t.Fatal("disabled account authenticated")
	}
	if _, err = s.Login(httptest.NewRecorder(), register, email, password); err != ErrUnauthorized {
		t.Fatal("disabled account could login")
	}
	if _, err = pool.Exec(ctx, "UPDATE users SET disabled_at=NULL WHERE id=$1", user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Current(third); err != ErrUnauthorized {
		t.Fatal("old cookie reactivated after re-enabling account")
	}
}

func TestAdminBootstrapAndSessionExpiry(t *testing.T) {
	pool := testDatabase(t)
	ctx := t.Context()
	s := New(pool, true)
	const email = "operator@example.test"
	const password = "test admin password"
	for range 2 {
		if err := s.EnsureAdmin(ctx, email, password); err != nil {
			t.Fatalf("bootstrap: %v", err)
		}
	}
	if err := s.EnsureAdmin(ctx, email, "other password"); err != ErrConflict {
		t.Fatal("bootstrap silently changed password")
	}
	w := httptest.NewRecorder()
	user, err := s.Login(w, httptest.NewRequest(http.MethodPost, "/api/login", nil), email, password)
	if err != nil || user.Role != "admin" {
		t.Fatalf("bootstrap login: %v", err)
	}
	r := requestWithCookie(w.Result().Cookies()[0].Value)
	if _, err = pool.Exec(ctx, `UPDATE auth_sessions SET created_at=now()-interval '8 days',
        expires_at=now()-interval '1 day' WHERE user_id=$1`, user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Current(r); err != ErrUnauthorized {
		t.Fatal("expired cookie still active")
	}
}
