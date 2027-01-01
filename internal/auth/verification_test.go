// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package auth

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/testdb"
)

func TestEmailVerificationBoundToOwnerAndPurpose(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s := New(pool, true)
		user, r := signInBrowser(t, s, accountEmail, true)
		other, second := signInBrowser(t, s, "other@example.test", true)
		key := enableMail(t, pool)
		var msg capturedCode
		require.ErrorIs(t, s.RequestCode(r, user.Email, "verify", key, msg.enqueue), ErrInvalid)
		require.ErrorIs(t, NewStaff(pool, true).RequestVerification(r, user, key, msg.enqueue), ErrUnauthorized)
		require.ErrorIs(t, s.RequestVerification(r, other, key, msg.enqueue), ErrUnauthorized)
		forged := user
		forged.Email = other.Email
		require.ErrorIs(t, s.RequestVerification(r, forged, key, msg.enqueue), ErrUnauthorized)
		require.Empty(t, msg)
		require.NoError(t, s.RequestVerification(r, user, key, msg.enqueue))
		require.Equal(t, "verify", msg.purpose)
		require.Equal(t, user.Email, msg.address)
		require.True(t, msg.current(t, pool, key))
		require.ErrorIs(t, s.RequestCode(r, user.Email, "reset", key, msg.enqueue), ErrRateLimit)
		require.ErrorIs(t, s.ResetPassword(r, user.Email, msg.code, newPassword, key), ErrCodeInvalid)
		require.ErrorIs(t, s.VerifyEmail(second, user, msg.code, key), ErrUnauthorized)
		require.ErrorIs(t, s.VerifyEmail(second, other, msg.code, key), ErrCodeInvalid)
		require.ErrorIs(t, s.VerifyEmail(r, forged, msg.code, key), ErrUnauthorized)
		require.True(t, msg.current(t, pool, key))

		// The code is consumed together with the verification and its audit row.
		var wg sync.WaitGroup
		replies := make(chan error, 4)
		for range cap(replies) {
			wg.Go(func() { replies <- s.VerifyEmail(r.Clone(t.Context()), user, msg.code, key) })
		}
		wg.Wait()
		close(replies)
		successes := 0
		for err := range replies {
			if err == nil {
				successes++
			} else {
				require.ErrorIs(t, err, ErrEmailVerified)
			}
		}
		require.Equal(t, 1, successes)
		require.False(t, msg.current(t, pool, key))
		var count int
		require.NoError(t, pool.QueryRowContext(t.Context(), "SELECT count(*) FROM audit_log WHERE action='account.email_verified' AND actor_id=$1 AND subject=$2", user.ID, user.ID).Scan(&count))
		require.Equal(t, 1, count)
		_, err := s.Current(r)
		require.NoError(t, err)
	})
}

func TestEmailVerificationAttemptsAndRevocation(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s := New(pool, true)
		user, r := signInBrowser(t, s, accountEmail, true)
		key := enableMail(t, pool)
		var msg capturedCode
		require.NoError(t, s.RequestVerification(r, user, key, msg.enqueue))
		for range 5 {
			require.True(t, msg.current(t, pool, key))
			require.ErrorIs(t, s.VerifyEmail(r, user, "bad", key), ErrCodeInvalid)
		}
		require.False(t, msg.current(t, pool, key))
		require.ErrorIs(t, s.VerifyEmail(r, user, msg.code, key), ErrCodeInvalid)

		mailExec(t, pool, "DELETE FROM auth_mail_limits")
		require.NoError(t, s.RequestVerification(r, user, key, msg.enqueue))
		mailExec(t, pool, "DELETE FROM auth_sessions WHERE user_id=$1", user.ID)
		require.ErrorIs(t, s.VerifyEmail(r, user, msg.code, key), ErrUnauthorized)
		mailExec(t, pool, "UPDATE users SET support_revision=support_revision+1 WHERE id=$1", user.ID)
		require.False(t, msg.current(t, pool, key))
	})
}
