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
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"subkite.local/subscriptions/db"
)

const (
	CookieName      = "subkite_session"
	StaffCookieName = "subkite_admin_session"
	sessionTTL      = 7 * 24 * time.Hour
	userScope       = "user"
	staffScope      = "staff"
)

var (
	ErrRegistrationClosed = errors.New("auth: registration closed")
	ErrUnauthorized       = errors.New("auth: unauthorized")
	ErrWrongPassword      = errors.New("auth: wrong current password")
	ErrInvalid            = errors.New("auth: invalid credentials format")
	ErrConflict           = errors.New("auth: account conflict")
	ErrRateLimit          = errors.New("auth: too many attempts")
)

type User struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Role  string `json:"role"`
}

// The support grant is independent of the stored role. Login and subsequent
// requests must both report the role from the same row as the account.
func sessionUser(row *sql.Row) (User, error) {
	var user User
	var support bool
	if err := row.Scan(&user.ID, &user.Email, &user.Role, &support); err != nil {
		return User{}, err
	}
	if user.Role == "user" && support {
		user.Role = "support"
	}
	return user, nil
}

type Service struct {
	pool   *db.DB
	secure bool
	scope  string
	limits limiter
}

func New(pool *db.DB, secureCookie bool) *Service {
	return &Service{pool: pool, secure: secureCookie, scope: userScope}
}

func NewStaff(pool *db.DB, secureCookie bool) *Service {
	return &Service{pool: pool, secure: secureCookie, scope: staffScope}
}

func (s *Service) IsStaff() bool { return s.scope == staffScope }

func (s *Service) CookieName() string {
	if s.IsStaff() {
		return StaffCookieName
	}
	return CookieName
}

// The listener selects the policy. A support account may sign in on either
// side, but its sessions, including renewed ones, belong to just one side.
func (s *Service) roleCondition() string {
	if s.IsStaff() {
		return "(role='admin' OR (role='user' AND support_enabled))"
	}
	return "role='user'"
}

func credentials(email, password string) (string, error) {
	if !validPassword(password) {
		return "", ErrInvalid
	}
	return normalizedEmail(email)
}

func normalizedEmail(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if len(email) > 254 {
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

func (s *Service) Register(w http.ResponseWriter, r *http.Request, email, password string) (User, error) {
	return s.RegisterWithCode(w, r, email, password, "", nil)
}

func (s *Service) RegisterWithCode(w http.ResponseWriter, r *http.Request, email, password, code string, key []byte) (User, error) {
	return s.signIn(w, r, email, password, &registration{code, key})
}

func (s *Service) Login(w http.ResponseWriter, r *http.Request, email, password string) (User, error) {
	return s.signIn(w, r, email, password, nil)
}

type registration struct {
	code string
	key  []byte
}

func (s *Service) signIn(w http.ResponseWriter, r *http.Request, email, password string, signup *registration) (User, error) {
	if signup != nil && s.IsStaff() {
		return User{}, ErrUnauthorized
	}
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
	if signup != nil {
		h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return User{}, err
		}
		hash = string(h)
	} else {
		hash, err = verify(ctx, s.pool, `SELECT password_hash FROM users
            WHERE email = $1 AND disabled_at IS NULL AND `+s.roleCondition(), email, password)
		if err != nil {
			return User{}, err
		}
	}

	tx, err := s.pool.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback()
	// The lock serializes issuance against the revocation trigger. Recheck the
	// exact hash in case an operator changed it while verification was running.
	args := []any{email, hash}
	query := s.pool.ForUpdate(`SELECT id, email, role, support_enabled FROM users
        WHERE email = $1 AND password_hash = $2 AND disabled_at IS NULL AND ` + s.roleCondition())
	missing := ErrUnauthorized
	if signup != nil {
		// Serialize account creation with the administrator closing registration.
		// SQLite already takes an immediate write lock at BEGIN.
		policy, err := readMailPolicy(ctx, tx, s.pool.ForUpdate(mailPolicyQuery))
		if err != nil {
			return User{}, err
		}
		if !policy.registration {
			return User{}, ErrRegistrationClosed
		}
		var verified sql.NullTime
		if policy.verify {
			if !policy.smtp {
				return User{}, ErrEmailDisabled
			}
			if len(signup.key) != 32 || signup.code == "" {
				return User{}, ErrCodeInvalid
			}
			if err = s.consumeCode(ctx, tx, signup.key, email, "register", signup.code, codeOwner{}); err != nil {
				return User{}, err
			}
			verified = sql.NullTime{Time: time.Now().UTC(), Valid: true}
		}
		args = append(args, uuid.NewString(), verified)
		query = `INSERT INTO users(email, password_hash,id,email_verified_at) VALUES ($1,$2,$3,$4)
            ON CONFLICT (email) DO NOTHING RETURNING id, email, role, support_enabled`
		missing = ErrConflict
	}
	user, err := sessionUser(tx.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, missing
	}
	if err != nil {
		return User{}, err
	}
	token, err := s.issueSession(r, tx, user.ID)
	if err != nil {
		return User{}, err
	}
	if err = tx.Commit(); err != nil {
		return User{}, err
	}
	s.cookie(w, token, int(sessionTTL.Seconds()))
	return user, nil
}

// issueSession rotates the old browser session inside the caller's transaction.
// The cookie must not be exposed until after the transaction commits.
func (s *Service) issueSession(r *http.Request, tx *sql.Tx, userID string) (string, error) {
	ctx := r.Context()
	if old := s.sessionDigest(r); old != nil {
		if _, err := tx.ExecContext(ctx, "DELETE FROM auth_sessions WHERE token_hash=$1 AND scope=$2", old, s.scope); err != nil {
			return "", err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM auth_sessions WHERE expires_at <= CURRENT_TIMESTAMP AND scope=$1", s.scope); err != nil {
		return "", err
	}
	token, digest := newToken()
	// Both databases generate public_id independently of the cookie and its digest.
	_, err := tx.ExecContext(ctx, `INSERT INTO auth_sessions(token_hash, user_id, expires_at, device, scope)
        VALUES ($1, $2, $3, $4, $5)`, digest, userID, time.Now().UTC().Add(sessionTTL), deviceLabel(r.UserAgent()), s.scope)
	if err != nil {
		return "", err
	}
	return token, nil
}

func (s *Service) Current(r *http.Request) (User, error) {
	digest := s.sessionDigest(r)
	if digest == nil {
		return User{}, ErrUnauthorized
	}
	user, err := sessionUser(s.pool.QueryRowContext(r.Context(), `
        SELECT u.id, u.email, u.role, u.support_enabled
        FROM auth_sessions s JOIN users u ON u.id = s.user_id
        WHERE s.token_hash=$1 AND s.scope=$2 AND s.expires_at > CURRENT_TIMESTAMP
            AND u.disabled_at IS NULL AND `+s.roleCondition(), digest, s.scope))
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrUnauthorized
	}
	return user, err
}

func (s *Service) Logout(w http.ResponseWriter, r *http.Request) error {
	if digest := s.sessionDigest(r); digest != nil {
		if _, err := s.pool.ExecContext(r.Context(), "DELETE FROM auth_sessions WHERE token_hash=$1 AND scope=$2", digest, s.scope); err != nil {
			return err
		}
	}
	s.cookie(w, "", -1)
	return nil
}

func (s *Service) CheckPassword(ctx context.Context, userID, password string) error {
	_, err := s.confirmedHash(ctx, userID, password)
	return err
}

func (s *Service) confirmedHash(ctx context.Context, userID, password string) (string, error) {
	if !validPassword(password) {
		return "", ErrUnauthorized
	}
	if !s.limits.allow("confirm:"+userID, 10, time.Now()) {
		return "", ErrRateLimit
	}
	return verify(ctx, s.pool, `SELECT password_hash FROM users
        WHERE id = $1 AND disabled_at IS NULL AND `+s.roleCondition(), userID, password)
}

func verify(ctx context.Context, pool *db.DB, query, key, password string) (string, error) {
	var hash string
	err := pool.QueryRowContext(ctx, query, key).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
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
		Name: s.CookieName(), Value: token, Path: "/", HttpOnly: true,
		Secure: s.secure, SameSite: http.SameSiteLaxMode, MaxAge: age,
	})
}

func newToken() (string, []byte) {
	var token [32]byte
	rand.Read(token[:])
	digest := sha256.Sum256(token[:])
	return base64.RawURLEncoding.EncodeToString(token[:]), digest[:]
}

func (s *Service) sessionDigest(r *http.Request) []byte {
	c, err := r.Cookie(s.CookieName())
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
