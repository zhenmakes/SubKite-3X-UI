// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"strconv"
	"time"

	"golang.org/x/crypto/bcrypt"

	"subkite.local/subscriptions/internal/inbox"
	"subkite.local/subscriptions/internal/store"
)

var (
	ErrCodeInvalid   = errors.New("auth: incorrect or expired verification code")
	ErrEmailDisabled = errors.New("auth: email function disabled")
	ErrEmailVerified = errors.New("auth: email already verified")
)

const mailPolicyQuery = `SELECT registration_enabled,verify_registration,password_recovery,smtp_enabled
	FROM site_settings WHERE id=1`

type mailPolicy struct {
	registration, verify, recovery, smtp bool
}

func readMailPolicy(ctx context.Context, q store.DBTX, query string) (mailPolicy, error) {
	var p mailPolicy
	err := q.QueryRowContext(ctx, query).Scan(&p.registration, &p.verify, &p.recovery, &p.smtp)
	return p, err
}

func (p mailPolicy) check(purpose string) error {
	switch purpose {
	case "register":
		if !p.registration {
			return ErrRegistrationClosed
		}
		if !p.verify || !p.smtp {
			return ErrEmailDisabled
		}
	case "reset":
		if !p.recovery || !p.smtp {
			return ErrEmailDisabled
		}
	case "verify":
		if !p.smtp {
			return ErrEmailDisabled
		}
	default:
		return ErrInvalid
	}
	return nil
}

// Each field is a canonical address, numeric value, internal identifier or
// bcrypt hash. Neither raw verification codes nor IP addresses go to these tables.
func mailDigest(key []byte, fields ...string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("subkite/auth-mail/v1"))
	for _, value := range fields {
		mac.Write([]byte{0})
		mac.Write([]byte(value))
	}
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

type codeOwner struct {
	id, hash string
	revision int64
}

const ownerQuery = `SELECT id,password_hash,support_revision,role='user' AND disabled_at IS NULL,email_verified_at IS NOT NULL
	FROM users WHERE email=$1`

// Reset and verification codes belong to a specific account and password,
// even if the address is reassigned. Registration requires no existing account.
func eligibleOwner(ctx context.Context, q store.DBTX, query, email, purpose string) (codeOwner, bool, error) {
	var o codeOwner
	var active, verified bool
	err := q.QueryRowContext(ctx, query, email).Scan(&o.id, &o.hash, &o.revision, &active, &verified)
	if errors.Is(err, sql.ErrNoRows) {
		return codeOwner{}, purpose == "register", nil
	}
	return o, err == nil && active && (purpose == "reset" || (purpose == "verify" && !verified)), err
}

func (o codeOwner) digest(key []byte, email, purpose, code string, expires int64) string {
	return mailDigest(key, "code", email, purpose, o.id, o.hash, strconv.FormatInt(o.revision, 10), strconv.FormatInt(expires, 10), code)
}

// Reserve all three windows in the challenge transaction. A failed window
// rolls back the others. Calls for ineligible recipients spend the same budget.
func reserveEmail(ctx context.Context, tx *sql.Tx, key []byte, email, peer string, now int64) error {
	if host, _, err := net.SplitHostPort(peer); err == nil {
		peer = host
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM auth_mail_limits WHERE expires_at<=$1", now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM auth_email_codes WHERE expires_at<=$1", now); err != nil {
		return err
	}
	for _, w := range []struct {
		scope, value string
		seconds      int64
		limit        int
	}{
		{"peer", peer, 3600, 60},
		{"cooldown", email, 60, 1},
		{"recipient", email, 3600, 6},
	} {
		result, err := tx.ExecContext(ctx, `INSERT INTO auth_mail_limits(bucket,expires_at,hits) VALUES ($1,$2,1)
			ON CONFLICT (bucket) DO UPDATE SET hits=auth_mail_limits.hits+1 WHERE auth_mail_limits.hits<$3`,
			mailDigest(key, w.scope, w.value), now+w.seconds, w.limit)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrRateLimit
		}
	}
	return nil
}

type enqueueCode func(context.Context, *sql.Tx, string, string, string, int64) error

// RequestCode queues at most one challenge. Public callers cannot tell
// whether an address was eligible from a success or a throttling response.
func (s *Service) RequestCode(r *http.Request, email, purpose string, key []byte, enqueue enqueueCode) error {
	if s.IsStaff() {
		return ErrUnauthorized
	}
	if purpose != "register" && purpose != "reset" {
		return ErrInvalid
	}
	return s.requestCode(r, email, purpose, "", key, enqueue)
}

// RequestVerification only targets the current user's registered address.
func (s *Service) RequestVerification(r *http.Request, user User, key []byte, enqueue enqueueCode) error {
	if s.IsStaff() || user.ID == "" {
		return ErrUnauthorized
	}
	return s.requestCode(r, user.Email, "verify", user.ID, key, enqueue)
}

func (s *Service) requestCode(r *http.Request, email, purpose, userID string, key []byte, enqueue enqueueCode) error {
	email, err := normalizedEmail(email)
	if err != nil {
		return err
	}
	if len(key) != 32 || enqueue == nil {
		return ErrEmailDisabled
	}
	ctx := r.Context()
	return s.pool.InTx(ctx, func(tx *sql.Tx) error {
		policy, err := readMailPolicy(ctx, tx, s.pool.ForShare(mailPolicyQuery))
		if err != nil {
			return err
		}
		if err = policy.check(purpose); err != nil {
			return err
		}
		if purpose == "verify" {
			if _, err = s.lockCurrent(r, tx, userID); err != nil {
				return err
			}
		}
		owner, eligible, err := eligibleOwner(ctx, tx, ownerQuery, email, purpose)
		if err != nil {
			return err
		}
		if purpose == "verify" {
			if owner.id != userID {
				return ErrUnauthorized
			}
			if !eligible {
				return ErrEmailVerified
			}
		}
		// Public flows must spend the same budget even for an unknown account.
		now := time.Now().Unix()
		if err = reserveEmail(ctx, tx, key, email, r.RemoteAddr, now); err != nil || !eligible {
			return err
		}
		n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
		if err != nil {
			return err
		}
		code := fmt.Sprintf("%06d", n.Int64())
		expires := now + 600
		_, err = tx.ExecContext(ctx, `INSERT INTO auth_email_codes(recipient_hash,purpose,code_hash,expires_at)
			VALUES ($1,$2,$3,$4) ON CONFLICT (recipient_hash,purpose) DO UPDATE SET
			code_hash=excluded.code_hash,expires_at=excluded.expires_at,attempts=0`,
			mailDigest(key, "email", email), purpose, owner.digest(key, email, purpose, code, expires), expires)
		if err != nil {
			return err
		}
		return enqueue(ctx, tx, email, purpose, code, expires)
	})
}

const readCodeQuery = `SELECT code_hash,expires_at FROM auth_email_codes
	WHERE recipient_hash=$1 AND purpose=$2 AND attempts<5`

// CodeCurrent lets a queued delivery discard stale, replaced or already
// consumed messages. It does not spend a verification attempt.
func CodeCurrent(ctx context.Context, q store.DBTX, key []byte, email, purpose, code string, expires int64) (bool, error) {
	if len(key) != 32 || expires <= time.Now().Unix() {
		return false, nil
	}
	policy, err := readMailPolicy(ctx, q, mailPolicyQuery)
	if err != nil || policy.check(purpose) != nil {
		return false, err
	}
	owner, eligible, err := eligibleOwner(ctx, q, ownerQuery, email, purpose)
	if err != nil || !eligible {
		return false, err
	}
	var hash string
	var deadline int64
	err = q.QueryRowContext(ctx, readCodeQuery, mailDigest(key, "email", email), purpose).Scan(&hash, &deadline)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil && deadline == expires && deadline > time.Now().Unix() &&
		hmac.Equal([]byte(hash), []byte(owner.digest(key, email, purpose, code, deadline))), err
}

// This must be the first write in the caller's transaction. On an incorrect
// attempt, commit only the failure count. On success, keep the deletion
// transactional with the registration or password change.
func (s *Service) consumeCode(ctx context.Context, tx *sql.Tx, key []byte, email, purpose, code string, owner codeOwner) error {
	recipient := mailDigest(key, "email", email)
	var hash string
	var expires int64
	err := tx.QueryRowContext(ctx, s.pool.ForUpdate(readCodeQuery), recipient, purpose).Scan(&hash, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrCodeInvalid
	}
	if err != nil {
		return err
	}
	if expires <= time.Now().Unix() {
		return ErrCodeInvalid
	}
	if len(code) != 6 || !hmac.Equal([]byte(hash), []byte(owner.digest(key, email, purpose, code, expires))) {
		if _, err = tx.ExecContext(ctx, "UPDATE auth_email_codes SET attempts=attempts+1 WHERE recipient_hash=$1 AND purpose=$2", recipient, purpose); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		return ErrCodeInvalid
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM auth_email_codes WHERE recipient_hash=$1 AND purpose=$2", recipient, purpose)
	return err
}

// VerifyEmail checks the current session again under the account lock. It
// never changes the login address, resets a password or opts in to mail.
func (s *Service) VerifyEmail(r *http.Request, user User, code string, key []byte) error {
	if s.IsStaff() || user.ID == "" {
		return ErrUnauthorized
	}
	if len(key) != 32 {
		return ErrEmailDisabled
	}
	ctx := r.Context()
	tx, err := s.pool.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	policy, err := readMailPolicy(ctx, tx, s.pool.ForShare(mailPolicyQuery))
	if err != nil {
		return err
	}
	if err = policy.check("verify"); err != nil {
		return err
	}
	if _, err = s.lockCurrent(r, tx, user.ID); err != nil {
		return err
	}
	owner, eligible, err := eligibleOwner(ctx, tx, ownerQuery, user.Email, "verify")
	if err != nil {
		return err
	}
	if owner.id != user.ID {
		return ErrUnauthorized
	}
	if !eligible {
		return ErrEmailVerified
	}
	if err = s.consumeCode(ctx, tx, key, user.Email, "verify", code, owner); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE users SET email_verified_at=CURRENT_TIMESTAMP WHERE id=$1", user.ID); err != nil {
		return err
	}
	if err = accountAudit(ctx, tx, user.ID, "account.email_verified", ""); err != nil {
		return err
	}
	return tx.Commit()
}

// ResetPassword never creates a session. The password trigger invalidates
// every session, including any held on the separate staff listener.
func (s *Service) ResetPassword(r *http.Request, email, code, password string, key []byte) error {
	if s.IsStaff() {
		return ErrUnauthorized
	}
	email, err := credentials(email, password)
	if err != nil {
		return err
	}
	if len(key) != 32 {
		return ErrEmailDisabled
	}
	if !s.limits.allowLogin(r.RemoteAddr, email) {
		return ErrRateLimit
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	ctx := r.Context()
	tx, err := s.pool.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	policy, err := readMailPolicy(ctx, tx, s.pool.ForShare(mailPolicyQuery))
	if err != nil {
		return err
	}
	if err = policy.check("reset"); err != nil {
		return err
	}
	owner, eligible, err := eligibleOwner(ctx, tx, s.pool.ForUpdate(ownerQuery), email, "reset")
	if err != nil {
		return err
	}
	if !eligible {
		return ErrCodeInvalid
	}
	if err = s.consumeCode(ctx, tx, key, email, "reset", code, owner); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE users SET password_hash=$2,email_verified_at=COALESCE(email_verified_at,CURRENT_TIMESTAMP) WHERE id=$1`, owner.id, string(hash)); err != nil {
		return err
	}
	if err = inbox.Add(ctx, tx, owner.id, "account.password", owner.id, "账号安全"); err != nil {
		return err
	}
	if err = accountAudit(ctx, tx, owner.id, "account.password_reset", ""); err != nil {
		return err
	}
	return tx.Commit()
}
