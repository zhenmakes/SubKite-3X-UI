// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package auth

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"subkite.local/subscriptions/internal/inbox"
)

// Session contains only metadata suitable for the account owner.
type Session struct {
	ID, Device           string
	Current              bool
	CreatedAt, ExpiresAt time.Time
}

// The label is a hint, never proof of identity. Do not store the original
// user agent, its version numbers, or network addresses.
func deviceLabel(agent string) string {
	agent = strings.ToLower(agent)
	var system, browser string
	switch {
	case strings.Contains(agent, "android"):
		system = "Android"
	case strings.Contains(agent, "iphone"), strings.Contains(agent, "ipad"), strings.Contains(agent, "ipod"):
		system = "iOS"
	case strings.Contains(agent, "windows"):
		system = "Windows"
	case strings.Contains(agent, "macintosh"):
		system = "macOS"
	case strings.Contains(agent, "cros "):
		system = "ChromeOS"
	case strings.Contains(agent, "linux"):
		system = "Linux"
	}
	switch {
	case strings.Contains(agent, "edg/"), strings.Contains(agent, "edga/"), strings.Contains(agent, "edgios/"):
		browser = "Edge"
	case strings.Contains(agent, "opr/"):
		browser = "Opera"
	case strings.Contains(agent, "firefox/"), strings.Contains(agent, "fxios/"):
		browser = "Firefox"
	case strings.Contains(agent, "chrome/"), strings.Contains(agent, "crios/"):
		browser = "Chrome"
	case strings.Contains(agent, "safari/"):
		browser = "Safari"
	}
	switch {
	case system != "" && browser != "":
		return system + " · " + browser
	case system != "" || browser != "":
		return system + browser
	default:
		return "未知设备"
	}
}

// Sessions uses one database snapshot for both the caller and the list.
func (s *Service) Sessions(r *http.Request, userID string) ([]Session, error) {
	digest := s.sessionDigest(r)
	if digest == nil {
		return nil, ErrUnauthorized
	}
	rows, err := s.pool.QueryContext(r.Context(), `
		SELECT s.public_id, s.device, s.token_hash=$1, s.created_at, s.expires_at
		FROM auth_sessions caller JOIN users u ON u.id=caller.user_id
		JOIN auth_sessions s ON s.user_id=u.id AND s.scope=caller.scope
		WHERE caller.token_hash=$1 AND u.id=$2 AND u.disabled_at IS NULL
		  AND caller.expires_at>$3 AND s.expires_at>$3 AND caller.scope=$4 AND `+s.roleCondition()+`
		ORDER BY (s.token_hash=$1) DESC, s.created_at DESC, s.public_id`, digest, userID, time.Now().UTC(), s.scope)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sessions []Session
	for rows.Next() {
		var item Session
		if err := rows.Scan(&item.ID, &item.Device, &item.Current, &item.CreatedAt, &item.ExpiresAt); err != nil {
			return nil, err
		}
		sessions = append(sessions, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(sessions) == 0 {
		return nil, ErrUnauthorized
	}
	return sessions, nil
}

// Lock the account before the caller's session, in the same order as login.
// Another request can revoke this session after HTTP authentication but
// before our transaction starts or while it waits for the user lock.
func (s *Service) lockCurrent(r *http.Request, tx *sql.Tx, userID string) (string, error) {
	digest := s.sessionDigest(r)
	if digest == nil {
		return "", ErrUnauthorized
	}
	ctx := r.Context()
	var active int
	err := tx.QueryRowContext(ctx, s.pool.ForUpdate(
		"SELECT 1 FROM users WHERE id=$1 AND disabled_at IS NULL AND "+s.roleCondition()), userID).Scan(&active)
	var id string
	if err == nil {
		err = tx.QueryRowContext(ctx, s.pool.ForUpdate(`SELECT public_id FROM auth_sessions
			WHERE user_id=$1 AND token_hash=$2 AND expires_at>$3 AND scope=$4`), userID, digest, time.Now().UTC(), s.scope).Scan(&id)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrUnauthorized
	}
	return id, err
}

// LockUserSession serializes changes to personal settings with revocation
// and concurrent writes. Only the customer portal can edit these settings.
func (s *Service) LockUserSession(r *http.Request, tx *sql.Tx, owner string) error {
	if s.IsStaff() {
		return ErrUnauthorized
	}
	_, err := s.lockCurrent(r, tx, owner)
	return err
}

func accountAudit(ctx context.Context, tx *sql.Tx, userID, action, detail string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO audit_log(actor_id,subject,action,detail)
		VALUES ($1,$2,$3,$4)`, userID, userID, action, detail)
	return err
}

func (s *Service) ChangePassword(w http.ResponseWriter, r *http.Request, userID, currentPassword, newPassword string) error {
	if s.sessionDigest(r) == nil {
		return ErrUnauthorized
	}
	if !validPassword(newPassword) || currentPassword == newPassword {
		return ErrInvalid
	}
	ctx := r.Context()
	// Both bcrypt operations run before acquiring database locks.
	oldHash, err := s.confirmedHash(ctx, userID, currentPassword)
	if errors.Is(err, ErrUnauthorized) {
		// A concurrent reset can invalidate the password and session together.
		// Only a still signed-in owner should be asked to retry the password.
		user, e := s.Current(r)
		if e != nil {
			return e
		}
		if user.ID != userID {
			return ErrUnauthorized
		}
		return ErrWrongPassword
	}
	if err != nil {
		return err
	}
	newHash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	var token string
	err = s.pool.InTx(ctx, func(tx *sql.Tx) error {
		if _, e := s.lockCurrent(r, tx, userID); e != nil {
			return e
		}
		// The existing password-change trigger removes all sessions.
		// Match the exact hash checked outside the transaction.
		var updated string
		e := tx.QueryRowContext(ctx, `UPDATE users SET password_hash=$2
			WHERE id=$1 AND password_hash=$3 AND disabled_at IS NULL RETURNING id`,
			userID, string(newHash), oldHash).Scan(&updated)
		if errors.Is(e, sql.ErrNoRows) {
			return ErrUnauthorized
		}
		if e != nil {
			return e
		}
		token, e = s.issueSession(r, tx, userID)
		if e != nil {
			return e
		}
		if e = inbox.Add(ctx, tx, userID, "account.password", userID, "账号安全"); e != nil {
			return e
		}
		return accountAudit(ctx, tx, userID, "account.password", "")
	})
	if err != nil {
		return err
	}
	s.cookie(w, token, int(sessionTTL.Seconds()))
	return nil
}

// RevokeSession ends one other session, or all others when id is empty.
func (s *Service) RevokeSession(r *http.Request, userID, id string) (int64, error) {
	ctx := r.Context()
	var count int64
	err := s.pool.InTx(ctx, func(tx *sql.Tx) error {
		current, err := s.lockCurrent(r, tx, userID)
		if err != nil {
			return err
		}
		if id == current {
			return ErrInvalid
		}
		action := "session.revoke_others"
		query := "DELETE FROM auth_sessions WHERE user_id=$1 AND public_id<>$2 AND expires_at>$3 AND scope=$4"
		args := []any{userID, current, time.Now().UTC(), s.scope}
		if id != "" {
			action = "session.revoke"
			query += " AND public_id=$5"
			args = append(args, id)
		}
		result, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return err
		}
		count, err = result.RowsAffected()
		if err != nil {
			return err
		}
		if count == 0 {
			if id != "" {
				return sql.ErrNoRows
			}
			return nil
		}
		return accountAudit(ctx, tx, userID, action, "count="+strconv.FormatInt(count, 10))
	})
	if err != nil {
		return 0, err
	}
	return count, nil
}
