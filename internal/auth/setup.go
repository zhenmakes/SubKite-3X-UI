// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package auth

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

// The persisted marker survives an administrator being disabled or removed.
// Also honor administrators created by an older binary during an upgrade.
func (s *Service) Initialized(ctx context.Context) (bool, error) {
	var ready bool
	err := s.pool.QueryRowContext(ctx, `SELECT initialized OR EXISTS (SELECT 1 FROM users WHERE role='admin')
 FROM installation WHERE id=1`).Scan(&ready)
	return ready, err
}

var (
	ErrSetupComplete = errors.New("auth: installation already initialized")
	ErrSetupToken    = errors.New("auth: invalid installation token")
)

// createAdmin is called with a hash computed before acquiring database locks.
// Web setup can claim the installation once. Explicit CLI provisioning can
// still add another admin but must serialize on the same installation row.
func createAdmin(ctx context.Context, tx *sql.Tx, email string, hash []byte, firstOnly bool) (User, error) {
	query := `UPDATE installation SET initialized=true WHERE id=1`
	source := "cli"
	if firstOnly {
		source = "web"
		query += ` AND NOT initialized AND NOT EXISTS (SELECT 1 FROM users WHERE role='admin')`
	}
	var id int
	err := tx.QueryRowContext(ctx, query+" RETURNING id").Scan(&id)
	if firstOnly && errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrSetupComplete
	}
	if err != nil {
		return User{}, err
	}
	user := User{ID: uuid.NewString(), Email: email, Role: "admin"}
	err = tx.QueryRowContext(ctx, `INSERT INTO users(id,email,password_hash,role) VALUES ($1,$2,$3,'admin')
 ON CONFLICT (email) DO NOTHING RETURNING id`, user.ID, email, string(hash)).Scan(&user.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrConflict
	}
	if err != nil {
		return User{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO audit_log(actor_id,subject,action,detail)
 VALUES($1,$2,'admin.created',$3)`, user.ID, user.ID, source)
	return user, err
}

// EnsureAdmin supports a repeatable operator command without ever promoting
// an ordinary user, changing passwords or reactivating a disabled account.
func (s *Service) EnsureAdmin(ctx context.Context, email, password string) error {
	email, err := credentials(email, password)
	if err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	err = s.pool.InTx(ctx, func(tx *sql.Tx) error {
		_, err := createAdmin(ctx, tx, email, hash, false)
		return err
	})
	if !errors.Is(err, ErrConflict) {
		return err
	}
	_, err = verify(ctx, s.pool, `SELECT password_hash FROM users
 WHERE email = $1 AND role = 'admin' AND disabled_at IS NULL`, email, password)
	if errors.Is(err, ErrUnauthorized) {
		return ErrConflict
	}
	return err
}

// Setup commits the first administrator, the installation flag, its audit
// entry, and a fresh login together. Credentials never enter the audit log.
func (s *Service) Setup(w http.ResponseWriter, r *http.Request, email, password, token, expected string) (User, error) {
	if !s.IsStaff() {
		return User{}, ErrUnauthorized
	}
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		peer = r.RemoteAddr
	}
	if !s.limits.allow("setup:"+peer, 12, time.Now()) {
		return User{}, ErrRateLimit
	}
	if expected != "" && subtle.ConstantTimeCompare([]byte(expected), []byte(token)) != 1 {
		return User{}, ErrSetupToken
	}
	email, err = credentials(email, password)
	if err != nil {
		return User{}, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return User{}, err
	}
	var user User
	var cookie string
	err = s.pool.InTx(r.Context(), func(tx *sql.Tx) error {
		var e error
		user, e = createAdmin(r.Context(), tx, email, hash, true)
		if e != nil {
			return e
		}
		cookie, e = s.issueSession(r, tx, user.ID)
		return e
	})
	if err != nil {
		return User{}, err
	}
	s.cookie(w, cookie, int(sessionTTL.Seconds()))
	return user, nil
}
