// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"crypto/rand"
	"database/sql"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/store"
	"subkite.local/subscriptions/internal/testdb"
)

func revokeFixture(t *testing.T, pool *db.DB) (*Service, store.Order, store.Subscription) {
	t.Helper()
	s, owner, _ := setup(t, pool)
	ctx := t.Context()
	o, err := s.Create(ctx, Purchase{Owner: owner, Kind: "purchase", Plan: "duo", Request: rand.Text()})
	require.NoError(t, err)
	o, err = s.payForTest(ctx, o.ID, owner)
	require.NoError(t, err)
	require.NoError(t, s.deliver(ctx, Deliver{Order: o.ID, Version: 1}))
	sub, err := store.New(pool).FindSubscription(ctx, o.SubscriptionID.String)
	require.NoError(t, err)
	require.Zero(t, sub.LinkRevision)
	require.Empty(t, sub.LinkHash)
	return s, o, sub
}

func TestRevokeLinkLifecycle(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, order, sub := revokeFixture(t, pool)
		ctx, owner, id := t.Context(), sub.OwnerID, sub.ID
		execFixture(t, pool, "INSERT INTO auth_sessions(token_hash,user_id,expires_at) VALUES($1,$2,$3)",
			make([]byte, 32), owner, time.Now().UTC().Add(time.Hour))
		_, err := s.IssueAtRevision(ctx, owner, id, -1)
		require.ErrorIs(t, err, ErrInvalid)
		for _, rev := range []int64{0, -1} {
			require.ErrorIs(t, s.RevokeLink(ctx, owner, id, rev), ErrInvalid)
		}
		require.ErrorIs(t, s.RevokeLink(ctx, owner, id, 1), ErrLinkConflict)
		first, err := s.IssueAtRevision(ctx, owner, id, 0)
		require.NoError(t, err)
		other := uuid.NewString()
		for _, rev := range []int64{1, 2} {
			_, err = s.IssueAtRevision(ctx, other, id, rev)
			require.ErrorIs(t, err, sql.ErrNoRows)
			require.ErrorIs(t, s.RevokeLink(ctx, other, id, rev), sql.ErrNoRows)
		}
		require.ErrorIs(t, s.RevokeLink(ctx, owner, uuid.NewString(), 1), sql.ErrNoRows)
		_, err = s.IssueAtRevision(ctx, owner, id, 0)
		require.ErrorIs(t, err, ErrLinkConflict)
		_, err = s.Download(ctx, strings.TrimPrefix(first, "/sub/"))
		require.NoError(t, err)
		for range 2 {
			require.NoError(t, s.RevokeLink(ctx, owner, id, 1))
		}
		_, err = s.Download(ctx, strings.TrimPrefix(first, "/sub/"))
		require.ErrorIs(t, err, sql.ErrNoRows)
		revoked, err := store.New(pool).FindSubscription(ctx, id)
		require.NoError(t, err)
		sub.LinkRevision = 1
		require.Equal(t, sub, revoked)
		count(t, s, "entitlements", 1)
		count(t, s, "delivery_tasks", 1)
		count(t, s, "auth_sessions", 1)
		checkNotifications(t, pool, order, "payment.applied", "delivery.delivered", "subscription.link", "subscription.link_revoked")

		second, err := s.IssueAtRevision(ctx, owner, id, 1)
		require.NoError(t, err)
		require.ErrorIs(t, s.RevokeLink(ctx, owner, id, 1), ErrLinkConflict)
		_, err = s.Download(ctx, strings.TrimPrefix(second, "/sub/"))
		require.NoError(t, err)
		third, err := s.Issue(ctx, owner, id)
		require.NoError(t, err)
		_, err = s.Download(ctx, strings.TrimPrefix(second, "/sub/"))
		require.ErrorIs(t, err, sql.ErrNoRows)
		require.ErrorIs(t, s.RevokeLink(ctx, owner, id, 2), ErrLinkConflict)
		active, err := s.Download(ctx, strings.TrimPrefix(third, "/sub/"))
		require.NoError(t, err)
		require.Equal(t, int64(3), active.LinkRevision)
	})
}

func TestRevokeLinkInactive(t *testing.T) {
	for _, tc := range []struct{ status, query string }{
		{"paused", "UPDATE subscriptions SET paused=true WHERE id=$1"},
		// The database clock can be slightly ahead of the Go test process.
		{"expired", "UPDATE subscriptions SET expires_at='2000-01-01 00:00:00+00:00' WHERE id=$1"},
		{"exhausted", "UPDATE subscriptions SET used_bytes=quota_bytes WHERE id=$1"},
		{"provisioning", "UPDATE subscriptions SET delivered_version=0 WHERE id=$1"},
	} {
		t.Run(tc.status, func(t *testing.T) {
			testdb.Each(t, func(t *testing.T, pool *db.DB) {
				s, _, sub := revokeFixture(t, pool)
				ctx, q := t.Context(), store.New(pool)
				_, err := s.Issue(ctx, sub.OwnerID, sub.ID)
				require.NoError(t, err)
				execFixture(t, pool, tc.query, sub.ID)
				before, err := q.FindSubscription(ctx, sub.ID)
				require.NoError(t, err)
				require.Equal(t, tc.status, SubscriptionStatus(before, time.Now()))
				require.Len(t, before.LinkHash, 32)
				_, err = s.IssueAtRevision(ctx, sub.OwnerID, sub.ID, 1)
				require.ErrorIs(t, err, ErrDisabled)
				require.NoError(t, s.RevokeLink(ctx, sub.OwnerID, sub.ID, 1))
				after, err := q.FindSubscription(ctx, sub.ID)
				require.NoError(t, err)
				before.LinkHash = nil
				require.Equal(t, before, after)
			})
		})
	}
}

func TestRevokeLinkConcurrency(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, order, sub := revokeFixture(t, pool)
		ctx, owner, id := t.Context(), sub.OwnerID, sub.ID
		var wg sync.WaitGroup
		var errs [8]error
		for i := range errs {
			wg.Go(func() { _, errs[i] = s.IssueAtRevision(ctx, owner, id, 0) })
		}
		wg.Wait()
		success := 0
		for _, err := range errs {
			if err == nil {
				success++
			} else {
				require.ErrorIs(t, err, ErrLinkConflict)
			}
		}
		require.Equal(t, 1, success)
		for i := range errs {
			wg.Go(func() { errs[i] = s.RevokeLink(ctx, owner, id, 1) })
		}
		wg.Wait()
		for _, err := range errs {
			require.NoError(t, err)
		}
		checkNotifications(t, pool, order, "payment.applied", "delivery.delivered", "subscription.link", "subscription.link_revoked")
		var revocations int
		require.NoError(t, pool.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_log
			WHERE actor_id=$1 AND subject=$2 AND action='subscription.link_revoked' AND detail=''`, owner, id).Scan(&revocations))
		require.Equal(t, 1, revocations)

		// An old retry cannot remove a replacement, regardless of which
		// request acquires the subscription lock first.
		var retryErr error
		wg.Go(func() { retryErr = s.RevokeLink(ctx, owner, id, 1) })
		replacement, err := s.IssueAtRevision(ctx, owner, id, 1)
		wg.Wait()
		require.NoError(t, err)
		if retryErr != nil {
			require.ErrorIs(t, retryErr, ErrLinkConflict)
		}
		current, err := s.Download(ctx, strings.TrimPrefix(replacement, "/sub/"))
		require.NoError(t, err)
		require.Equal(t, int64(2), current.LinkRevision)
	})
}

func TestRevokeLinkRollback(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, order, sub := revokeFixture(t, pool)
		ctx, owner, id := t.Context(), sub.OwnerID, sub.ID
		first, err := s.Issue(ctx, owner, id)
		require.NoError(t, err)
		fail := "ALTER TABLE audit_log ADD CONSTRAINT fail_revoke CHECK (action <> 'subscription.link_revoked')"
		restore := "ALTER TABLE audit_log DROP CONSTRAINT fail_revoke"
		if pool.SQLite() {
			fail = `CREATE TRIGGER fail_revoke BEFORE INSERT ON audit_log WHEN NEW.action='subscription.link_revoked'
				BEGIN SELECT RAISE(ABORT,'test failure'); END`
			restore = "DROP TRIGGER fail_revoke"
		}
		execFixture(t, pool, fail)
		require.Error(t, s.RevokeLink(ctx, owner, id, 1))
		execFixture(t, pool, restore)
		active, err := s.Download(ctx, strings.TrimPrefix(first, "/sub/"))
		require.NoError(t, err)
		require.Equal(t, int64(1), active.LinkRevision)
		checkNotifications(t, pool, order, "payment.applied", "delivery.delivered", "subscription.link")
		execFixture(t, pool, "UPDATE subscriptions SET link_revision=$1 WHERE id=$2", int64(math.MaxInt64), id)
		_, err = s.Issue(ctx, owner, id)
		require.ErrorIs(t, err, ErrLinkConflict)
		require.NoError(t, s.RevokeLink(ctx, owner, id, math.MaxInt64))
	})
}
