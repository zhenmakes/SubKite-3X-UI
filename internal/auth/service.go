// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

// Package auth owns local accounts and revocable opaque browser sessions.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

const (
	CookieName = "subkite_session"
	sessionTTL = 7 * 24 * time.Hour
)

var (
	ErrUnauthorized = errors.New("auth: unauthorized")
	ErrInvalid      = errors.New("auth: invalid credentials format")
	ErrConflict     = errors.New("auth: account conflict")
	ErrRateLimit    = errors.New("auth: too many attempts")
)

type User struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Role  string `json:"role"`
}

type Service struct {
	pool   *pgxpool.Pool
	secure bool
	limits limiter
}

func New(pool *pgxpool.Pool, secureCookie bool) *Service {
	return &Service{pool: pool, secure: secureCookie}
}

func credentials(email, password string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if len(email) > 254 || !validPassword(password) {
		return "", ErrInvalid
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || len(addr.Name) > 0 || strings.LastIndexByte(email, '@') > 64 {
		return "", ErrInvalid
	}
	return email, nil
}

func validPassword(password string) bool {
	return len(password) <= 72 && utf8.ValidString(password) && utf8.RuneCountInString(password) >= 8
}

// EnsureAdmin is for explicit operator bootstrap only. A registration that
// claimed the address first must never inherit administrator privileges.
func (s *Service) EnsureAdmin(ctx context.Context, email, password string) error {
	email, err := credentials(email, password)
	if err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	result, err := s.pool.Exec(ctx, `
        INSERT INTO users(email, password_hash, role) VALUES ($1, $2, 'admin')
        ON CONFLICT (email) DO NOTHING`, email, string(hash))
	if err != nil || result.RowsAffected() == 1 {
		return err
	}
	var existing string
	err = s.pool.QueryRow(ctx, `
        SELECT password_hash FROM users
        WHERE email = $1 AND role = 'admin' AND disabled_at IS NULL`, email).Scan(&existing)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(existing), []byte(password)) != nil {
		return ErrConflict
	}
	return nil
}

func (s *Service) Register(w http.ResponseWriter, r *http.Request, email, password string) (User, error) {
	return s.signIn(w, r, email, password, true)
}

func (s *Service) Login(w http.ResponseWriter, r *http.Request, email, password string) (User, error) {
	return s.signIn(w, r, email, password, false)
}

func (s *Service) signIn(w http.ResponseWriter, r *http.Request, email, password string, registering bool) (User, error) {
	ctx := r.Context()
	email, err := credentials(email, password)
	if err != nil {
		return User{}, err
	}
	if !s.limits.allowLogin(r.RemoteAddr, email) {
		return User{}, ErrRateLimit
	}
	// Do expensive password work before taking a transaction or row lock.
	var hash string
	if registering {
		h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return User{}, err
		}
		hash = string(h)
	} else {
		hash, err = verify(ctx, s.pool, `SELECT password_hash FROM users
            WHERE email = $1 AND disabled_at IS NULL`, email, password)
		if err != nil {
			return User{}, err
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback(ctx)
	// The lock serializes issuance against the revocation trigger. Recheck the
	// exact hash in case an operator changed it while verification was running.
	query := `SELECT id::text, email, role FROM users
        WHERE email = $1 AND password_hash = $2 AND disabled_at IS NULL FOR UPDATE`
	missing := ErrUnauthorized
	if registering {
		query = `INSERT INTO users(email, password_hash) VALUES ($1, $2)
            ON CONFLICT (email) DO NOTHING RETURNING id::text, email, role`
		missing = ErrConflict
	}
	var user User
	err = tx.QueryRow(ctx, query, email, hash).Scan(&user.ID, &user.Email, &user.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, missing
	}
	if err != nil {
		return User{}, err
	}
	if old := sessionDigest(r); old != nil {
		if _, err = tx.Exec(ctx, "DELETE FROM auth_sessions WHERE token_hash = $1", old); err != nil {
			return User{}, err
		}
	}
	if _, err = tx.Exec(ctx, "DELETE FROM auth_sessions WHERE expires_at <= now()"); err != nil {
		return User{}, err
	}
	token, digest := newToken()
	_, err = tx.Exec(ctx, `INSERT INTO auth_sessions(token_hash, user_id, expires_at)
        VALUES ($1, $2, now() + $3 * interval '1 second')`, digest, user.ID, sessionTTL.Seconds())
	if err != nil {
		return User{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return User{}, err
	}
	s.cookie(w, token, int(sessionTTL.Seconds()))
	return user, nil
}

func (s *Service) Current(r *http.Request) (User, error) {
	digest := sessionDigest(r)
	if digest == nil {
		return User{}, ErrUnauthorized
	}
	var user User
	err := s.pool.QueryRow(r.Context(), `
        SELECT u.id::text, u.email, u.role
        FROM auth_sessions s JOIN users u ON u.id = s.user_id
        WHERE s.token_hash = $1 AND s.expires_at > now() AND u.disabled_at IS NULL`, digest).
		Scan(&user.ID, &user.Email, &user.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrUnauthorized
	}
	return user, err
}

func (s *Service) Logout(w http.ResponseWriter, r *http.Request) error {
	if digest := sessionDigest(r); digest != nil {
		if _, err := s.pool.Exec(r.Context(), "DELETE FROM auth_sessions WHERE token_hash = $1", digest); err != nil {
			return err
		}
	}
	s.cookie(w, "", -1)
	return nil
}

func (s *Service) CheckPassword(ctx context.Context, userID, password string) error {
	if !validPassword(password) {
		return ErrUnauthorized
	}
	if !s.limits.allow("confirm:"+userID, 10, time.Now()) {
		return ErrRateLimit
	}
	_, err := verify(ctx, s.pool, `SELECT password_hash FROM users
        WHERE id = $1 AND disabled_at IS NULL`, userID, password)
	return err
}

func verify(ctx context.Context, pool *pgxpool.Pool, query, key, password string) (string, error) {
	var hash string
	err := pool.QueryRow(ctx, query, key).Scan(&hash)
	if errors.Is(err, pgx.ErrNoRows) {
		// Unknown, disabled, and incorrect-password attempts all do bcrypt work.
		_, _ = bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		return "", ErrUnauthorized
	}
	if err != nil {
		return "", err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return "", ErrUnauthorized
	}
	return hash, nil
}

func (s *Service) cookie(w http.ResponseWriter, token string, age int) {
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: token, Path: "/", HttpOnly: true,
		Secure: s.secure, SameSite: http.SameSiteLaxMode, MaxAge: age,
	})
}

func newToken() (string, []byte) {
	var token [32]byte
	rand.Read(token[:])
	digest := sha256.Sum256(token[:])
	return base64.RawURLEncoding.EncodeToString(token[:]), digest[:]
}

func sessionDigest(r *http.Request) []byte {
	c, err := r.Cookie(CookieName)
	if err != nil || len(c.Value) != base64.RawURLEncoding.EncodedLen(32) {
		return nil
	}
	token, err := base64.RawURLEncoding.Strict().DecodeString(c.Value)
	if err != nil || len(token) != 32 {
		return nil
	}
	digest := sha256.Sum256(token)
	return digest[:]
}
