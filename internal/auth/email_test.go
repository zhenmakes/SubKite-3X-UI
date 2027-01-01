// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/testdb"
)

type capturedCode struct {
	address, purpose, code string
	expires                int64
}

func (c *capturedCode) enqueue(_ context.Context, _ *sql.Tx, email, purpose, code string, expires int64) error {
	*c = capturedCode{email, purpose, code, expires}
	return nil
}

func (c capturedCode) current(t *testing.T, pool *db.DB, key []byte) bool {
	t.Helper()
	ok, err := CodeCurrent(t.Context(), pool, key, c.address, c.purpose, c.code, c.expires)
	require.NoError(t, err)
	return ok
}

func mailExec(t *testing.T, pool *db.DB, stmt string, args ...any) {
	t.Helper()
	_, err := pool.ExecContext(t.Context(), stmt, args...)
	require.NoError(t, err)
}

func enableMail(t *testing.T, pool *db.DB) []byte {
	t.Helper()
	mailExec(t, pool, `UPDATE site_settings SET smtp_enabled=true,smtp_host='mail.example.test',
		smtp_from_address='sender@example.test',verify_registration=true,password_recovery=true WHERE id=1`)
	key := make([]byte, 32)
	rand.Read(key)
	return key
}

func mailRequest(t *testing.T) *http.Request {
	t.Helper()
	return httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil)
}

func TestEmailRegistration(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, r := New(pool, true), mailRequest(t)
		var msg capturedCode
		require.ErrorIs(t, s.RequestCode(r, accountEmail, "register", make([]byte, 32), msg.enqueue), ErrEmailDisabled)
		key := enableMail(t, pool)
		_, err := s.Register(httptest.NewRecorder(), r, accountEmail, oldPassword)
		require.ErrorIs(t, err, ErrCodeInvalid)
		require.ErrorIs(t, s.RequestCode(r, "owner@example.test\r\nBcc:admin@example.test", "register", key, msg.enqueue), ErrInvalid)
		require.ErrorIs(t, s.RequestCode(r, accountEmail, "unknown", key, msg.enqueue), ErrInvalid)
		require.ErrorIs(t, NewStaff(pool, true).RequestCode(r, accountEmail, "register", key, msg.enqueue), ErrUnauthorized)
		before := time.Now().Unix()
		require.NoError(t, s.RequestCode(r, "  OWNER@example.test ", "register", key, msg.enqueue))
		require.Equal(t, accountEmail, msg.address)
		require.Equal(t, "register", msg.purpose)
		require.Regexp(t, "^[0-9]{6}$", msg.code)
		require.GreaterOrEqual(t, msg.expires, before+600)
		require.LessOrEqual(t, msg.expires, time.Now().Unix()+600)
		require.True(t, msg.current(t, pool, key))
		require.False(t, msg.current(t, pool, make([]byte, 32)))
		mailExec(t, pool, "UPDATE site_settings SET registration_enabled=false")
		require.False(t, msg.current(t, pool, key))
		require.ErrorIs(t, s.RequestCode(r, accountEmail, "register", key, msg.enqueue), ErrRegistrationClosed)
		_, err = s.RegisterWithCode(httptest.NewRecorder(), r, accountEmail, oldPassword, msg.code, key)
		require.ErrorIs(t, err, ErrRegistrationClosed)
		mailExec(t, pool, "UPDATE site_settings SET registration_enabled=true")
		_, err = s.RegisterWithCode(httptest.NewRecorder(), r, "other@example.test", oldPassword, msg.code, key)
		require.ErrorIs(t, err, ErrCodeInvalid)
		require.ErrorIs(t, s.ResetPassword(r, accountEmail, msg.code, newPassword, key), ErrCodeInvalid)
		w := httptest.NewRecorder()
		user, err := s.RegisterWithCode(w, r, accountEmail, oldPassword, msg.code, key)
		require.NoError(t, err)
		online, err := s.Current(browserCookie(t, s, w))
		require.NoError(t, err)
		require.Equal(t, user, online)
		var verified bool
		require.NoError(t, pool.QueryRowContext(t.Context(), "SELECT email_verified_at IS NOT NULL FROM users WHERE id=$1", user.ID).Scan(&verified))
		require.True(t, verified)
		require.False(t, msg.current(t, pool, key))
		_, err = s.RegisterWithCode(httptest.NewRecorder(), r, accountEmail, oldPassword, msg.code, key)
		require.ErrorIs(t, err, ErrCodeInvalid)
	})
}

func TestEmailCodeFailuresAndRollback(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, r, key := New(pool, true), mailRequest(t), enableMail(t, pool)
		var msg capturedCode
		offline := errors.New("queue unavailable")
		err := s.RequestCode(r, accountEmail, "register", key, func(ctx context.Context, tx *sql.Tx, email, purpose, code string, expires int64) error {
			current, err := CodeCurrent(ctx, tx, key, email, purpose, code, expires)
			require.NoError(t, err)
			require.True(t, current)
			return offline
		})
		require.ErrorIs(t, err, offline)
		require.NoError(t, s.RequestCode(r, accountEmail, "register", key, msg.enqueue))
		var recipient, stored string
		require.NoError(t, pool.QueryRowContext(t.Context(), "SELECT recipient_hash,code_hash FROM auth_email_codes").Scan(&recipient, &stored))
		require.NotEqual(t, accountEmail, recipient)
		require.NotEqual(t, msg.code, stored)
		wrong := "000000"
		if msg.code == wrong {
			wrong = "111111"
		}
		for i := 1; i <= 5; i++ {
			// Use a fresh service each time. The challenge limit lives in the DB.
			_, err = New(pool, true).RegisterWithCode(httptest.NewRecorder(), r, accountEmail, oldPassword, wrong, key)
			require.ErrorIs(t, err, ErrCodeInvalid)
			require.Equal(t, i < 5, msg.current(t, pool, key))
		}
		_, err = s.RegisterWithCode(httptest.NewRecorder(), r, accountEmail, oldPassword, msg.code, key)
		require.ErrorIs(t, err, ErrCodeInvalid)
		mailExec(t, pool, "UPDATE auth_mail_limits SET expires_at=0 WHERE bucket=$1", mailDigest(key, "cooldown", accountEmail))
		require.NoError(t, s.RequestCode(r, accountEmail, "register", key, msg.enqueue))
		require.True(t, msg.current(t, pool, key))
		mailExec(t, pool, "UPDATE auth_email_codes SET expires_at=0")
		require.False(t, msg.current(t, pool, key))
		_, err = s.RegisterWithCode(httptest.NewRecorder(), r, accountEmail, oldPassword, msg.code, key)
		require.ErrorIs(t, err, ErrCodeInvalid)
	})
}

func TestEmailRequestLimits(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, r, key := New(pool, true), mailRequest(t), enableMail(t, pool)
		const peer = "192.0.2.5"
		r.RemoteAddr = peer + ":1234"
		var queued atomic.Int32
		enqueue := func(context.Context, *sql.Tx, string, string, string, int64) error { queued.Add(1); return nil }
		var wg sync.WaitGroup
		var accepted, limited atomic.Int32
		for range 8 {
			wg.Go(func() {
				switch New(pool, true).RequestCode(r, accountEmail, "register", key, enqueue) {
				case nil:
					accepted.Add(1)
				case ErrRateLimit:
					limited.Add(1)
				}
			})
		}
		wg.Wait()
		require.EqualValues(t, 1, accepted.Load())
		require.EqualValues(t, 7, limited.Load())
		require.EqualValues(t, 1, queued.Load())
		// The same address cannot alternate purposes to bypass the cooldown.
		require.ErrorIs(t, s.RequestCode(r, " OWNER@example.test ", "reset", key, enqueue), ErrRateLimit)
		for i := 2; i <= 7; i++ {
			mailExec(t, pool, "UPDATE auth_mail_limits SET expires_at=0 WHERE bucket=$1", mailDigest(key, "cooldown", accountEmail))
			err := s.RequestCode(r, accountEmail, "register", key, enqueue)
			if i == 7 {
				require.ErrorIs(t, err, ErrRateLimit)
			} else {
				require.NoError(t, err)
			}
		}
		// Unknown recipients receive no reset mail, but consume identical budgets.
		for i := 6; i < 60; i++ {
			r.RemoteAddr = fmt.Sprintf("%s:%d", peer, 2200+i)
			require.NoError(t, s.RequestCode(r, fmt.Sprintf("missing%d@example.test", i), "reset", key, enqueue))
		}
		require.EqualValues(t, 6, queued.Load())
		r.Header.Set("X-Forwarded-For", "192.0.2.9")
		require.ErrorIs(t, s.RequestCode(r, "more@example.test", "register", key, enqueue), ErrRateLimit)
		r.RemoteAddr = "192.0.2.9:1234"
		require.NoError(t, s.RequestCode(r, "more@example.test", "register", key, enqueue))
		mailExec(t, pool, "UPDATE auth_mail_limits SET expires_at=0")
		require.NoError(t, s.RequestCode(r, accountEmail, "register", key, enqueue))
	})
}

func TestEmailRecoveryEligibility(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, r := New(pool, true), mailRequest(t)
		u, _ := signInBrowser(t, s, accountEmail, true)
		mailExec(t, pool, "UPDATE users SET disabled_at=CURRENT_TIMESTAMP WHERE id=$1", u.ID)
		mailExec(t, pool, "INSERT INTO users(id,email,password_hash,role) VALUES ($1,'admin@example.test','locked','admin')", uuid.NewString())
		key := enableMail(t, pool)
		var msg capturedCode
		for _, email := range []string{accountEmail, "admin@example.test", "missing@example.test"} {
			require.NoError(t, s.RequestCode(r, email, "reset", key, msg.enqueue))
			require.ErrorIs(t, s.RequestCode(r, email, "reset", key, msg.enqueue), ErrRateLimit)
			require.ErrorIs(t, s.ResetPassword(r, email, "123456", newPassword, key), ErrCodeInvalid)
			require.Empty(t, msg.address)
		}
		mailExec(t, pool, "UPDATE auth_mail_limits SET expires_at=0")
		require.NoError(t, s.RequestCode(r, accountEmail, "register", key, msg.enqueue))
		require.Empty(t, msg.address)
	})
}

func TestEmailRecoveryBoundToCurrentAccount(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, r := New(pool, true), mailRequest(t)
		u, browser := signInBrowser(t, s, accountEmail, true)
		key := enableMail(t, pool)
		var msg capturedCode
		require.NoError(t, s.RequestCode(r, accountEmail, "reset", key, msg.enqueue))
		require.True(t, msg.current(t, pool, key))
		mailExec(t, pool, "UPDATE users SET email='other@example.test' WHERE id=$1", u.ID)
		require.False(t, msg.current(t, pool, key))
		require.ErrorIs(t, s.ResetPassword(r, accountEmail, msg.code, newPassword, key), ErrCodeInvalid)
		require.ErrorIs(t, s.ResetPassword(r, "other@example.test", msg.code, newPassword, key), ErrCodeInvalid)
		mailExec(t, pool, "UPDATE users SET email=$1 WHERE id=$2", accountEmail, u.ID)
		require.NoError(t, s.ChangePassword(httptest.NewRecorder(), browser, u.ID, oldPassword, newPassword))
		require.False(t, msg.current(t, pool, key))
		require.ErrorIs(t, s.ResetPassword(r, accountEmail, msg.code, oldPassword, key), ErrCodeInvalid)
	})
}

func TestEmailRecoverySingleUse(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, r := New(pool, true), mailRequest(t)
		u, _ := signInBrowser(t, s, accountEmail, true)
		unrelated, other := signInBrowser(t, s, "other@example.test", true)
		setSupport(t, pool, u.ID, true)
		_, userBrowser := signInBrowser(t, s, accountEmail, false)
		staff := NewStaff(pool, true)
		_, staffBrowser := signInBrowser(t, staff, accountEmail, false)
		key := enableMail(t, pool)
		var msg capturedCode
		require.NoError(t, s.RequestCode(r, accountEmail, "reset", key, msg.enqueue))
		require.ErrorIs(t, staff.ResetPassword(r, accountEmail, msg.code, newPassword, key), ErrUnauthorized)
		require.ErrorIs(t, s.ResetPassword(r, accountEmail, msg.code, "short", key), ErrInvalid)
		mailExec(t, pool, "UPDATE site_settings SET password_recovery=false")
		require.False(t, msg.current(t, pool, key))
		require.ErrorIs(t, s.ResetPassword(r, accountEmail, msg.code, newPassword, key), ErrEmailDisabled)
		mailExec(t, pool, "UPDATE site_settings SET password_recovery=true")
		var wg sync.WaitGroup
		results := make([]error, 2)
		for i := range results {
			wg.Go(func() { results[i] = s.ResetPassword(r, accountEmail, msg.code, newPassword, key) })
		}
		wg.Wait()
		require.ElementsMatch(t, []error{nil, ErrCodeInvalid}, results)
		require.False(t, msg.current(t, pool, key))
		_, err := staff.Current(staffBrowser)
		require.ErrorIs(t, err, ErrUnauthorized)
		_, err = s.Current(userBrowser)
		require.ErrorIs(t, err, ErrUnauthorized)
		otherUser, err := s.Current(other)
		require.NoError(t, err)
		require.Equal(t, unrelated, otherUser)
		_, err = s.Login(httptest.NewRecorder(), r, accountEmail, oldPassword)
		require.ErrorIs(t, err, ErrUnauthorized)
		_, err = s.Login(httptest.NewRecorder(), r, accountEmail, newPassword)
		require.NoError(t, err)
		var count int
		require.NoError(t, pool.QueryRowContext(t.Context(), `SELECT count(*) FROM audit_log WHERE subject=$1 AND action='account.password_reset' AND detail=''`, u.ID).Scan(&count))
		require.Equal(t, 1, count)
	})
}
