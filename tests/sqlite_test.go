// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"context"
	"crypto/rand"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/adapters/demopanel"
	"subkite.local/subscriptions/internal/auth"
	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/store"
)

// Exercise the actual River worker, HTTP boundary and file persistence with
// no external services or credentials, including on a fresh CI checkout.
func TestSQLiteLifecycle(t *testing.T) {
	ctx := t.Context()
	file := filepath.Join(t.TempDir(), "subscriptions.sqlite")
	pool := openTestFile(t, file)
	email, password := "admin@example.test", rand.Text()
	require.NoError(t, auth.New(pool, false).EnsureAdmin(ctx, email, password))
	require.NoError(t, pool.Close())

	pool = openTestFile(t, file)
	key := make([]byte, 32)
	rand.Read(key)
	service, err := commerce.New(pool, demopanel.Panel{Pool: pool}, key, true)
	require.NoError(t, err)
	startWorker(t, service)
	userURL, adminURL := shopOrigins(t, pool, service, key)
	t.Setenv("SUBKITE_TEST_URL", userURL)
	t.Setenv("SUBKITE_TEST_ADMIN_URL", adminURL)
	t.Setenv("SUBKITE_TEST_ADMIN_EMAIL", email)
	t.Setenv("SUBKITE_TEST_ADMIN_PASSWORD", password)
	t.Run("HTTP", TestLocalDemoLifecycle)
}

func openTestFile(t *testing.T, path string) *db.DB {
	t.Helper()
	pool, err := db.Open(t.Context(), "sqlite", path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	require.NoError(t, db.Migrate(t.Context(), pool))
	return pool
}

func startWorker(t *testing.T, service *commerce.Service) {
	t.Helper()
	require.NoError(t, service.Start(context.Background()))
	t.Cleanup(func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		require.NoError(t, service.Stop(shutdown))
	})
}

// Commit a paid order without any consumer. Reopen the same file with an
// independent worker and check that the original job completes exactly once.
func TestSQLiteQueueSurvivesRestart(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "queue.db")
	pool := openTestFile(t, path)
	key := make([]byte, 32)
	rand.Read(key)
	owner := uuid.NewString()
	_, err := pool.ExecContext(ctx, "INSERT INTO users(id,email,password_hash) VALUES ($1,'queued@example.test','locked')", owner)
	require.NoError(t, err)
	producer, err := commerce.New(pool, demopanel.Panel{Pool: pool}, key, false)
	require.NoError(t, err)
	order, err := producer.Create(ctx, commerce.Purchase{Owner: owner, Plan: "duo", Kind: "purchase", Request: rand.Text()})
	require.NoError(t, err)
	channel := stubChannel{commerce.Receipt{
		Transaction: rand.Text(), Order: order.ID, Amount: order.AmountMinor, Currency: order.Currency,
	}}
	paid, err := producer.Receive(ctx, channel, nil, nil)
	require.NoError(t, err)
	require.Equal(t, "processing", paid.Status)
	require.NoError(t, pool.Close())

	reopened := openTestFile(t, path)
	worker, err := commerce.New(reopened, demopanel.Panel{Pool: reopened}, key, true)
	require.NoError(t, err)
	startWorker(t, worker)
	q := store.New(reopened)
	require.Eventually(t, func() bool {
		o, err := q.FindOrder(ctx, paid.ID)
		return err == nil && o.Status == "delivered" && o.SubscriptionID == paid.SubscriptionID
	}, 10*time.Second, 100*time.Millisecond)
	var entitlements, lines int
	require.NoError(t, reopened.QueryRowContext(ctx, "SELECT (SELECT COUNT(*) FROM entitlements), (SELECT COUNT(*) FROM demo_bindings)").Scan(&entitlements, &lines))
	require.Equal(t, 1, entitlements)
	require.Equal(t, 2, lines)
}
