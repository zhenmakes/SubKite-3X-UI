// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/testdb"
)

func TestAccountSessionLifecycle(t *testing.T) { testdb.Each(t, checkAccountSessionLifecycle) }
func checkAccountSessionLifecycle(t *testing.T, pool *db.DB) {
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
	err = pool.QueryRowContext(ctx, `SELECT u.password_hash <> $1 AND length(s.token_hash) = 32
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
	if _, err = pool.ExecContext(ctx, "UPDATE users SET disabled_at=CURRENT_TIMESTAMP WHERE id=$1", user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Current(third); err != ErrUnauthorized {
		t.Fatal("disabled account authenticated")
	}
	if _, err = s.Login(httptest.NewRecorder(), register, email, password); err != ErrUnauthorized {
		t.Fatal("disabled account could login")
	}
	if _, err = pool.ExecContext(ctx, "UPDATE users SET disabled_at=NULL WHERE id=$1", user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Current(third); err != ErrUnauthorized {
		t.Fatal("old cookie reactivated after re-enabling account")
	}
}

func TestAdminBootstrapAndSessionExpiry(t *testing.T) {
	testdb.Each(t, checkAdminBootstrapAndSessionExpiry)
}
func checkAdminBootstrapAndSessionExpiry(t *testing.T, pool *db.DB) {
	ctx := t.Context()
	s := NewStaff(pool, true)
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
	r := browserCookie(t, s, w)
	if got, err := s.Current(r); err != nil || got != user {
		t.Fatal("administrator session missing before expiry")
	}
	if _, err = pool.ExecContext(ctx, `UPDATE auth_sessions SET created_at=$2, expires_at=$3 WHERE user_id=$1`, user.ID, time.Now().UTC().AddDate(0, 0, -8), time.Now().UTC().AddDate(0, 0, -1)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Current(r); err != ErrUnauthorized {
		t.Fatal("expired cookie still active")
	}
}
