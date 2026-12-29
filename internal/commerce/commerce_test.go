// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/lines"
	"subkite.local/subscriptions/internal/store"
	"subkite.local/subscriptions/internal/testdb"
)

func TestLimits(t *testing.T) {
	now := time.Now()
	sub := store.Subscription{PlanID: "duo", QuotaBytes: 100, UsedBytes: 100, ExpiresAt: sql.NullTime{Time: now.Add(time.Hour), Valid: true}, DeliveredVersion: 1, Version: 1}
	require.Equal(t, "exhausted", SubscriptionStatus(sub, now))
	require.True(t, canAdd(sub, "duo", now))
	require.False(t, canAdd(sub, "duo", now.Add(time.Hour)))
	sub.Paused = true
	require.False(t, canAdd(sub, "duo", now))
	require.False(t, canAdd(sub, "other", now))
	require.Equal(t, "expired", OrderStatus(store.Order{Status: "pending", PayBefore: sql.NullTime{Time: now, Valid: true}}, now))
}

type panelRecorder struct {
	offline  string
	bound    map[string]Target
	calls    []Target
	onEnsure func(Target) error
}

func (p *panelRecorder) Ensure(_ context.Context, target Target) error {
	p.calls = append(p.calls, target)
	if target.Line == p.offline {
		return ErrUnavailable
	}
	if p.onEnsure != nil {
		if err := p.onEnsure(target); err != nil {
			return err
		}
	}
	p.bound[target.Line] = target
	return nil
}

func (p *panelRecorder) Check(_ context.Context, targets []Target) (map[string]bool, error) {
	applied := make(map[string]bool, len(p.bound))
	for line := range p.bound {
		applied[line] = false
	}
	for _, target := range targets {
		if b, ok := p.bound[target.Line]; ok {
			b.Expires, target.Expires = b.Expires.UTC(), target.Expires.UTC()
			applied[target.Line] = target == b
		}
	}
	return applied, nil
}

func setup(t *testing.T, pool *db.DB) (*Service, string, *panelRecorder) {
	t.Helper()
	user := uuid.NewString()
	_, e := pool.ExecContext(t.Context(), "INSERT INTO users(id,email,password_hash) VALUES ($1,'test@example.test','locked')", user)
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
	require.NoError(t, s.pool.QueryRowContext(t.Context(), "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&n))
	require.Equal(t, want, n, table)
}

func TestAtomicityAndConcurrency(t *testing.T) { testdb.Each(t, checkAtomicityAndConcurrency) }
func checkAtomicityAndConcurrency(t *testing.T, pool *db.DB) {
	s, u, _ := setup(t, pool)
	ctx := t.Context()
	buy := Purchase{Owner: u, Kind: "purchase", Request: rand.Text(), Plan: "duo"}
	o, e := s.Create(ctx, buy)
	require.NoError(t, e)
	// Fail an operation AFTER River InsertTx to prove no orphan message survives.
	fail, restore := `ALTER TABLE audit_log ADD CONSTRAINT fail_test CHECK(action <> 'payment.applied')`, `ALTER TABLE audit_log DROP CONSTRAINT fail_test`
	if pool.SQLite() {
		fail, restore = `CREATE TRIGGER fail_test BEFORE INSERT ON audit_log WHEN NEW.action='payment.applied' BEGIN SELECT RAISE(ABORT,'test failure'); END`, `DROP TRIGGER fail_test`
	}
	_, e = s.pool.ExecContext(ctx, fail)
	require.NoError(t, e)
	_, e = s.Pay(ctx, o.ID, u)
	require.Error(t, e)
	for _, name := range []string{"entitlements", "subscriptions", "payment_events", "delivery_tasks", "river_job"} {
		count(t, s, name, 0)
	}
	_, e = s.pool.ExecContext(ctx, restore)
	require.NoError(t, e)
	_, e = s.pool.ExecContext(ctx, "UPDATE plans SET price_minor=299,days=7,active=false")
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

func TestPartialRecoveryAndReplay(t *testing.T) { testdb.Each(t, checkPartialRecoveryAndReplay) }
func checkPartialRecoveryAndReplay(t *testing.T, pool *db.DB) {
	s, u, p := setup(t, pool)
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
	sub, e := q.FindSubscription(ctx, o.SubscriptionID.String)
	require.NoError(t, e)
	require.False(t, sub.ExpiresAt.Valid)
	items, e := lines.Decode(sub.LineSnapshot)
	require.NoError(t, e)
	require.Equal(t, []lines.Item{
		{Code: "JP", Name: "日本", Status: "ready"},
		{Code: "US", Name: "美国", Status: "failed"},
	}, items)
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
	require.Len(t, p.calls, 5)
	require.Equal(t, "US", p.calls[2].Line)
	require.True(t, p.calls[2].Expires.IsZero())
	expiry := p.bound["US"].Expires
	require.False(t, expiry.IsZero())
	require.NoError(t, s.deliver(ctx, job))
	require.Equal(t, expiry, p.bound["JP"].Expires)
	require.Equal(t, expiry, p.bound["US"].Expires)
	count(t, s, "entitlements", 1)
	_, e = s.Retry(ctx, u, o.ID, "stale retry")
	require.ErrorIs(t, e, ErrConflict)
}

func TestSignedReceipts(t *testing.T) { testdb.Each(t, checkSignedReceipts) }
func checkSignedReceipts(t *testing.T, pool *db.DB) {
	s, u, _ := setup(t, pool)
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
