// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"database/sql"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/store"
	"subkite.local/subscriptions/internal/testdb"
)

func TestGrantSerializesWithCancellationAndReceipt(t *testing.T) {
	for _, action := range []string{"cancel", "receipt"} {
		t.Run(action, func(t *testing.T) {
			testdb.Each(t, func(t *testing.T, pool *db.DB) {
				ctx := t.Context()
				s, admin, o := reviewFixture(t, pool)
				var wg sync.WaitGroup
				var grantErr, otherErr error
				wg.Go(func() { _, grantErr = s.Grant(ctx, admin, o.ID, "赠送体验", false) })
				wg.Go(func() {
					if action == "cancel" {
						_, otherErr = s.Cancel(ctx, o.ID, o.OwnerID)
					} else {
						_, otherErr = s.payForTest(ctx, o.ID, o.OwnerID)
					}
				})
				wg.Wait()
				got, err := store.New(pool).FindOrder(ctx, o.ID)
				require.NoError(t, err)
				if got.GrantedAt.Valid {
					require.NoError(t, grantErr)
					require.False(t, got.PaidAt.Valid)
					if action == "cancel" {
						require.ErrorIs(t, otherErr, ErrConflict)
					} else {
						require.NoError(t, otherErr)
						require.Equal(t, int32(1), got.ReviewPending)
					}
				} else {
					require.ErrorIs(t, grantErr, ErrConflict)
					require.NoError(t, otherErr)
					if action == "cancel" {
						require.Equal(t, "cancelled", got.Status)
						count(t, s, "entitlements", 0)
						count(t, s, "river_job", 0)
						return
					}
					require.True(t, got.PaidAt.Valid)
				}
				count(t, s, "entitlements", 1)
				count(t, s, "subscriptions", 1)
				count(t, s, "river_job", 1)
			})
		})
	}
}

func TestGrantRetryUsesGrantTime(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, admin, o := reviewFixture(t, pool)
		_, err := s.Grant(ctx, o.OwnerID, o.ID, "无权操作", false)
		require.ErrorIs(t, err, sql.ErrNoRows)
		execFixture(t, pool, "UPDATE users SET disabled_at=CURRENT_TIMESTAMP WHERE id=$1", o.OwnerID)
		_, err = s.Grant(ctx, admin, o.ID, "收件人已禁用", false)
		require.ErrorIs(t, err, ErrDisabled)
		execFixture(t, pool, "UPDATE users SET disabled_at=NULL WHERE id=$1", o.OwnerID)
		granted, err := s.Grant(ctx, admin, o.ID, "首次赠送", false)
		require.NoError(t, err)
		s.panel.(*panelRecorder).offline = "US"
		require.NoError(t, s.deliver(ctx, Deliver{Order: o.ID, Version: 1}))
		var next time.Time
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT next_run FROM delivery_tasks WHERE order_id=$1", o.ID).Scan(&next))
		require.True(t, next.Equal(granted.GrantedAt.Time.Add(15*time.Second)))
		count(t, s, "payment_events", 0)
	})
}

func TestChannelDisabledAndLegacyOrder(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, admin, o := reviewFixture(t, pool)
		_, err := s.Receive(t.Context(), nil, nil, nil)
		require.ErrorIs(t, err, ErrDisabled)
		execFixture(t, pool, "UPDATE orders SET legacy_payment=true WHERE id=$1", o.ID)
		_, err = s.payForTest(t.Context(), o.ID, o.OwnerID)
		require.ErrorIs(t, err, ErrDisabled)
		_, err = s.Grant(t.Context(), admin, o.ID, "历史订单", false)
		require.ErrorIs(t, err, ErrConflict)
		count(t, s, "payment_events", 0)
		count(t, s, "entitlements", 0)
	})
}
