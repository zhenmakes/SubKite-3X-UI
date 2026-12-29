// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"database/sql"

	"subkite.local/subscriptions/internal/store"
)

// PostgreSQL locks each affected row. SQLite's BEGIN IMMEDIATE has
// already reserved the writer before any of these reads.
type lockedQueries struct {
	*store.Queries
	sqlite bool
}

func (s *Service) locked(tx *sql.Tx) lockedQueries {
	return lockedQueries{store.New(tx), s.pool.SQLite()}
}
func (q lockedQueries) LockOrder(ctx context.Context, id string) (store.Order, error) {
	if q.sqlite {
		return q.FindOrder(ctx, id)
	}
	return q.Queries.LockOrder(ctx, id)
}
func (q lockedQueries) LockSubscription(ctx context.Context, id string) (store.Subscription, error) {
	if q.sqlite {
		return q.FindSubscription(ctx, id)
	}
	return q.Queries.LockSubscription(ctx, id)
}
func (q lockedQueries) PlanForPurchase(ctx context.Context, id string) (store.Plan, error) {
	if q.sqlite {
		return q.AvailablePlan(ctx, id)
	}
	return q.Queries.PlanForPurchase(ctx, id)
}
