// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/store"
	"subkite.local/subscriptions/internal/testdb"
)

func TestOrderingPause(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, owner, _ := setup(t, pool)
		// Ordering is open by default, even before administrator setup.
		buy := Purchase{Owner: owner, Kind: "purchase", Plan: "duo", Request: rand.Text()}
		first, err := s.Create(ctx, buy)
		require.NoError(t, err)
		first, err = s.payForTest(ctx, first.ID, owner)
		require.NoError(t, err)
		require.NoError(t, s.deliver(ctx, Deliver{Order: first.ID, Version: 1}))
		sub := first.SubscriptionID.String
		cancel, err := s.Create(ctx, Purchase{Owner: owner, Kind: "purchase", Plan: "duo", Request: rand.Text()})
		require.NoError(t, err)
		requests := []Purchase{
			{Owner: owner, Kind: "purchase", Plan: "duo", Request: rand.Text()},
			{Owner: owner, Kind: "renew", Plan: "duo", Target: sub, Request: rand.Text()},
			{Owner: owner, Kind: "topup", Plan: "duo", Target: sub, Request: rand.Text()},
		}
		pending := make([]store.Order, len(requests))
		for i, p := range requests {
			pending[i], err = s.Create(ctx, p)
			require.NoError(t, err)
		}
		execFixture(t, pool, "UPDATE site_settings SET ordering_paused=true WHERE id=1")
		for i, p := range requests {
			existing, err := s.Create(ctx, p)
			require.NoError(t, err)
			require.Equal(t, pending[i].ID, existing.ID)
			changed := p
			changed.Plan = "other"
			_, err = s.Create(ctx, changed)
			require.ErrorIs(t, err, ErrConflict)
			requests[i].Request = rand.Text()
			_, err = s.Create(ctx, requests[i])
			require.ErrorIs(t, err, ErrOrderingPaused)
		}
		count(t, s, "orders", 5)
		var created int
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_log WHERE action='order.created'").Scan(&created))
		require.Equal(t, 5, created)
		cancelled, err := s.Cancel(ctx, cancel.ID, owner)
		require.NoError(t, err)
		require.Equal(t, "cancelled", cancelled.Status)
		for i, o := range pending {
			_, err = s.payForTest(ctx, o.ID, owner)
			require.NoError(t, err)
			require.NoError(t, s.deliver(ctx, Deliver{Order: o.ID, Version: int32(i + 1)}))
			got, err := store.New(pool).FindOrder(ctx, o.ID)
			require.NoError(t, err)
			require.Equal(t, "delivered", got.Status)
		}
		replay, err := s.Create(ctx, buy)
		require.NoError(t, err)
		require.Equal(t, first.ID, replay.ID)
		require.Equal(t, "delivered", replay.Status)
		execFixture(t, pool, "UPDATE site_settings SET ordering_paused=false WHERE id=1")
		for _, p := range requests {
			_, err = s.Create(ctx, p)
			require.NoError(t, err)
		}
		count(t, s, "orders", 8)
	})
}

func TestOrderingMissingSettings(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, owner, _ := setup(t, pool)
		execFixture(t, pool, "DELETE FROM site_settings WHERE id=1")
		_, err := s.Create(t.Context(), Purchase{Owner: owner, Kind: "purchase", Plan: "duo", Request: rand.Text()})
		require.NoError(t, err)
	})
}

func TestOrderingWaitsForPolicyCommit(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, owner, _ := setup(t, pool)
		buy := Purchase{Owner: owner, Kind: "purchase", Plan: "duo", Request: rand.Text()}
		tx, err := pool.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer tx.Rollback()
		_, err = tx.ExecContext(ctx, "UPDATE site_settings SET ordering_paused=true WHERE id=1")
		require.NoError(t, err)

		// A concurrent buyer cannot observe the previous open policy while
		// the administrator is holding the settings write lock.
		wait, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
		defer cancel()
		_, err = s.Create(wait, buy)
		require.Error(t, err)
		require.ErrorIs(t, wait.Err(), context.DeadlineExceeded)
		require.NoError(t, tx.Commit())
		_, err = s.Create(ctx, buy)
		require.ErrorIs(t, err, ErrOrderingPaused)
		count(t, s, "orders", 0)
		count(t, s, "audit_log", 0)
	})
}
