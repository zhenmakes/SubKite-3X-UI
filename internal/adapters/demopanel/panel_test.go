// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package demopanel

import (
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/testdb"
)

func TestBindingReadbackAndStaleWrites(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		p := Panel{Pool: pool}
		disabled := commerce.Target{Subscriber: "one", Line: "LAB_1", Version: 1, Quota: 100}
		active := disabled
		active.Expires = time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond)
		check := func(want map[string]bool, targets ...commerce.Target) {
			t.Helper()
			got, err := p.Check(ctx, targets)
			require.NoError(t, err)
			require.Equal(t, want, got)
		}
		require.NoError(t, p.Ensure(ctx, disabled))
		check(map[string]bool{"LAB_1": true}, disabled)
		check(map[string]bool{"LAB_1": false}, active)
		require.NoError(t, p.Ensure(ctx, active))
		require.ErrorIs(t, p.Ensure(ctx, disabled), commerce.ErrConflict)
		check(map[string]bool{"LAB_1": true}, active)
		increased := active
		increased.Version++
		increased.Quota += 50
		require.NoError(t, p.Ensure(ctx, increased))
		require.ErrorIs(t, p.Ensure(ctx, active), commerce.ErrConflict)
		check(map[string]bool{"LAB_1": true}, increased)
		changeQuota := func(targets []commerce.Target) error {
			return pool.InTx(ctx, func(tx *sql.Tx) error {
				return p.ResetQuota(ctx, tx, targets, 95)
			})
		}
		require.ErrorIs(t, changeQuota([]commerce.Target{active}), commerce.ErrConflict)
		require.NoError(t, changeQuota([]commerce.Target{increased}))
		require.ErrorIs(t, changeQuota([]commerce.Target{increased}), commerce.ErrConflict)
		increased.Quota = 95
		check(map[string]bool{"LAB_1": true}, increased)
		for _, change := range []func(*commerce.Target){
			func(v *commerce.Target) { v.Quota++ },
			func(v *commerce.Target) { v.Version++ },
			func(v *commerce.Target) { v.Expires = v.Expires.Add(time.Second) },
			func(v *commerce.Target) { v.Line = "MISSING" },
		} {
			mismatch := increased
			change(&mismatch)
			check(map[string]bool{"LAB_1": false}, mismatch)
		}

		second, third, unrelated := increased, increased, increased
		second.Line, third.Line, unrelated.Subscriber = "LAB_2", "LAB_3", "two"
		p.Offline = second.Line
		require.ErrorIs(t, p.Ensure(ctx, second), commerce.ErrUnavailable)
		require.NoError(t, p.Ensure(ctx, third))
		require.NoError(t, p.Ensure(ctx, unrelated))
		check(map[string]bool{"LAB_1": true, "LAB_3": true}, increased, second, third)
		p.Offline = ""
		require.NoError(t, p.Ensure(ctx, second))
		check(map[string]bool{"LAB_1": true, "LAB_2": true, "LAB_3": true}, increased, second, third)
		for _, invalid := range [][]commerce.Target{nil, {increased, increased}, {increased, unrelated}} {
			_, err := p.Check(ctx, invalid)
			require.ErrorIs(t, err, commerce.ErrUnavailable)
		}
	})
}
