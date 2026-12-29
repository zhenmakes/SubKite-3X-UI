// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/store"
)

func TestLimits(t *testing.T) {
	now := time.Now()
	sub := store.Subscription{PlanID: "duo", QuotaBytes: 100, UsedBytes: 100, ExpiresAt: pgtype.Timestamptz{Time: now.Add(time.Hour), Valid: true}, DeliveredVersion: 1, Version: 1}
	require.Equal(t, "exhausted", SubscriptionStatus(sub, now))
	require.True(t, canAdd(sub, "duo", now))
	require.False(t, canAdd(sub, "duo", now.Add(time.Hour)))
	sub.Paused = true
	require.False(t, canAdd(sub, "duo", now))
	require.False(t, canAdd(sub, "other", now))
	require.Equal(t, "expired", OrderStatus(store.Order{Status: "pending", PayBefore: pgtype.Timestamptz{Time: now, Valid: true}}, now))
}

type panelRecorder struct {
	offline string
	bound   map[string]Target
}

func (p *panelRecorder) Ensure(_ context.Context, target Target) error {
	if target.Line == p.offline {
		return ErrUnavailable
	}
	p.bound[target.Line] = target
	return nil
}
func setup(t *testing.T) (*Service, string, *panelRecorder) {
	t.Helper()
	dsn := os.Getenv("SUBKITE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL 18")
	}
	cfg, e := pgxpool.ParseConfig(dsn)
	if e != nil || cfg.ConnConfig.Database != "subkite_test" {
		t.Fatal("expected dedicated subkite_test")
	}
	name := "commerce_test_" + hex.EncodeToString([]byte(rand.Text())[:10])
	schema := pgx.Identifier{name}.Sanitize()
	cfg.ConnConfig.RuntimeParams["search_path"] = name
	cfg.MaxConns = 12
	ctx := t.Context()
	pool, e := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, e)
	t.Cleanup(pool.Close)
	_, e = pool.Exec(ctx, "CREATE SCHEMA "+schema)
	require.NoError(t, e)
	t.Cleanup(func() {
		clean, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_, err := pool.Exec(clean, "DROP SCHEMA "+schema+" CASCADE")
		require.NoError(t, err)
	})
	require.NoError(t, db.Migrate(ctx, pool))
	require.NoError(t, db.Migrate(ctx, pool))
	var user string
	e = pool.QueryRow(ctx, "INSERT INTO users(email,password_hash) VALUES ('test@example.test','locked') RETURNING id::text").Scan(&user)
	require.NoError(t, e)
	p := &panelRecorder{bound: map[string]Target{}}
	key := make([]byte, 32)
	rand.Read(key)
	s, e := New(pool, p, key, false)
	require.NoError(t, e)
	return s, user, p
}

func count(t *testing.T, s *Service, table string, want int) {
	t.Helper()
	var n int
	require.NoError(t, s.pool.QueryRow(t.Context(), "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&n))
	require.Equal(t, want, n, table)
}

func TestAtomicityAndConcurrency(t *testing.T) {
	s, u, _ := setup(t)
	ctx := t.Context()
	buy := Purchase{Owner: u, Kind: "purchase", Request: rand.Text(), Plan: "duo"}
	o, e := s.Create(ctx, buy)
	require.NoError(t, e)
	// Fail an operation AFTER River InsertTx to prove no orphan message survives.
	_, e = s.pool.Exec(ctx, `ALTER TABLE audit_log ADD CONSTRAINT fail_test CHECK(action <> 'payment.applied')`)
	require.NoError(t, e)
	_, e = s.Pay(ctx, o.ID, u)
	require.Error(t, e)
	for _, name := range []string{"entitlements", "subscriptions", "payment_events", "delivery_tasks", "river_job"} {
		count(t, s, name, 0)
	}
	_, e = s.pool.Exec(ctx, `ALTER TABLE audit_log DROP CONSTRAINT fail_test`)
	require.NoError(t, e)
	_, e = s.pool.Exec(ctx, "UPDATE plans SET price_minor=299,days=7,active=false")
	require.NoError(t, e)
	ch := make(chan error, 12)
	for i := 0; i < cap(ch); i++ {
		go func() {
			paid, e := s.Pay(ctx, o.ID, u)
			if e == nil && (paid.AmountMinor != 1900 || paid.Days != 30) {
				e = errors.New("changed snapshot")
			}
			ch <- e
		}()
	}
	for i := 0; i < cap(ch); i++ {
		require.NoError(t, <-ch)
	}
	for _, name := range []string{"entitlements", "subscriptions", "payment_events", "delivery_tasks", "river_job"} {
		count(t, s, name, 1)
	}
}

func TestPartialRecoveryAndReplay(t *testing.T) {
	s, u, p := setup(t)
	ctx := t.Context()
	o, e := s.Create(ctx, Purchase{Owner: u, Kind: "purchase", Request: rand.Text(), Plan: "duo"})
	require.NoError(t, e)
	o, e = s.Pay(ctx, o.ID, u)
	require.NoError(t, e)
	p.offline = "US"
	job := Deliver{Order: o.ID, Version: 1}
	require.NoError(t, s.deliver(ctx, job))
	require.Len(t, p.bound, 1)
	require.True(t, p.bound["JP"].Expires.IsZero())
	q := store.New(s.pool)
	sub, e := q.LockSubscription(ctx, o.SubscriptionID.String)
	require.NoError(t, e)
	require.False(t, sub.ExpiresAt.Valid)
	require.Equal(t, "ready", sub.Jp)
	require.Equal(t, "failed", sub.Us)
	_, e = s.Issue(ctx, u, sub.ID)
	require.ErrorIs(t, e, ErrDisabled)
	p.offline = ""
	_, e = s.Retry(ctx, u, o.ID, "resolved test incident")
	require.NoError(t, e)
	// The original, already scheduled retry must not change the later result.
	job.Attempt = 1
	require.NoError(t, s.deliver(ctx, job))
	require.Len(t, p.bound, 1)
	job.Attempt = 2
	require.NoError(t, s.deliver(ctx, job))
	expiry := p.bound["US"].Expires
	require.False(t, expiry.IsZero())
	require.NoError(t, s.deliver(ctx, job))
	require.Equal(t, expiry, p.bound["JP"].Expires)
	require.Equal(t, expiry, p.bound["US"].Expires)
	count(t, s, "entitlements", 1)
	_, e = s.Retry(ctx, u, o.ID, "stale retry")
	require.ErrorIs(t, e, ErrConflict)
}

func TestSignedReceipts(t *testing.T) {
	s, u, _ := setup(t)
	ctx := t.Context()
	o, e := s.Create(ctx, Purchase{Owner: u, Kind: "purchase", Request: rand.Text(), Plan: "duo"})
	require.NoError(t, e)
	receipt := DemoReceipt{"subkite-demo", "sandbox-1", o.ID, "paid", "1899", "CNY"}
	raw, e := json.Marshal(receipt)
	require.NoError(t, e)
	sig := hex.EncodeToString(sign(s.key, raw))
	_, e = s.Receive(ctx, append(raw, ' '), sig)
	require.ErrorIs(t, e, ErrSignature)
	count(t, s, "payment_events", 0)
	for i := 0; i < 2; i++ {
		got, e := s.Receive(ctx, raw, sig)
		require.NoError(t, e)
		require.Equal(t, "review", got.Status)
	}
	count(t, s, "payment_events", 1)
	count(t, s, "river_job", 0)
	count(t, s, "subscriptions", 0)
}
