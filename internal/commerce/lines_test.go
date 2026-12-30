// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"crypto/rand"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/lines"
	"subkite.local/subscriptions/internal/store"
	"subkite.local/subscriptions/internal/testdb"
)

func execFixture(t *testing.T, pool *db.DB, sql string, args ...any) {
	t.Helper()
	_, err := pool.ExecContext(t.Context(), sql, args...)
	require.NoError(t, err)
}

func checkProgress(t *testing.T, pool *db.DB, id, status string, want []lines.Item) store.Subscription {
	t.Helper()
	q := store.New(pool)
	order, err := q.FindOrder(t.Context(), id)
	require.NoError(t, err)
	require.Equal(t, status, order.Status)
	sub, err := q.FindSubscription(t.Context(), order.SubscriptionID.String)
	require.NoError(t, err)
	require.Equal(t, order.LineSnapshot, sub.LineSnapshot)
	items, err := lines.Decode(sub.LineSnapshot)
	require.NoError(t, err)
	require.Equal(t, want, items)
	return sub
}

func TestUnavailablePlanLines(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		s, user, _ := setup(t, pool)
		purchase := Purchase{Owner: user, Plan: "duo", Kind: "purchase", Request: rand.Text()}
		for _, change := range []string{
			"UPDATE service_lines SET enabled=false WHERE code='US'",
			"DELETE FROM plan_lines WHERE plan_id='duo'",
		} {
			execFixture(t, pool, change)
			_, err := s.Create(t.Context(), purchase)
			require.ErrorIs(t, err, ErrUnavailable)
			count(t, s, "orders", 0)
		}
	})
}

func TestPartialDeliveryRollbackAndExhaustedRetries(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, user, p := setup(t, pool)
		o, err := s.Create(ctx, Purchase{Owner: user, Plan: "duo", Kind: "purchase", Request: rand.Text()})
		require.NoError(t, err)
		o, err = s.payForTest(ctx, o.ID, user)
		require.NoError(t, err)
		job := Deliver{Order: o.ID, Version: 1}
		p.offline = "US"
		// Fail the subscription update after the order write and retry enqueue.
		fail := "ALTER TABLE subscriptions ADD CONSTRAINT fail_delivery CHECK (line_snapshot NOT LIKE '%failed%')"
		restore := "ALTER TABLE subscriptions DROP CONSTRAINT fail_delivery"
		if pool.SQLite() {
			fail = `CREATE TRIGGER fail_delivery BEFORE UPDATE ON subscriptions WHEN NEW.line_snapshot LIKE '%failed%'
			  BEGIN SELECT RAISE(ABORT,'test failure'); END`
			restore = "DROP TRIGGER fail_delivery"
		}
		execFixture(t, pool, fail)
		require.Error(t, s.deliver(ctx, job))
		execFixture(t, pool, restore)
		count(t, s, "river_job", 1)
		checkNotifications(t, pool, o, "payment.applied")
		want := []lines.Item{
			{Code: "JP", Name: "日本", Status: "pending"},
			{Code: "US", Name: "美国", Status: "pending"},
		}
		checkProgress(t, pool, o.ID, "processing", want)
		require.Len(t, p.bound, 1)
		want[0].Status, want[1].Status = "ready", "failed"
		for attempt := 0; attempt <= 4; attempt++ {
			job.Attempt = attempt
			p.calls = nil
			require.NoError(t, s.deliver(ctx, job))
			require.Len(t, p.calls, 1)
			require.Equal(t, "US", p.calls[0].Line)
		}
		sub := checkProgress(t, pool, o.ID, "failed", want)
		require.False(t, sub.ExpiresAt.Valid)
		count(t, s, "river_job", 5)
		checkNotifications(t, pool, o, "payment.applied", "delivery.partial", "delivery.failed")
		_, err = s.Retry(ctx, user, o.ID, "recovered after outage")
		require.NoError(t, err)
		p.offline = ""
		job.Attempt = 6
		require.NoError(t, s.deliver(ctx, job))
		want[1].Status = "ready"
		sub = checkProgress(t, pool, o.ID, "delivered", want)
		require.True(t, sub.ExpiresAt.Valid)
		checkNotifications(t, pool, o, "payment.applied", "delivery.partial", "delivery.failed", "delivery.delivered")
	})
}

func TestSingleLineActivationReplay(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, user, p := setup(t, pool)
		execFixture(t, pool, "DELETE FROM plan_lines WHERE plan_id='duo'")
		execFixture(t, pool, "INSERT INTO service_lines(code,name) VALUES ('LAB','测试线路')")
		execFixture(t, pool, "INSERT INTO plan_lines(plan_id,line_code,position) VALUES ('duo','LAB',1)")
		o, err := s.Create(ctx, Purchase{Owner: user, Plan: "duo", Kind: "purchase", Request: rand.Text()})
		require.NoError(t, err)
		o, err = s.payForTest(ctx, o.ID, user)
		require.NoError(t, err)
		job := Deliver{Order: o.ID, Version: 1}
		// Interleave workers deterministically. The second worker completes
		// preparation then exits before confirming activation. A late failure
		// reported by the first worker must not overwrite the new phase.
		p.onEnsure = func(target Target) error {
			require.True(t, target.Expires.IsZero())
			other, cancel := context.WithCancel(ctx)
			defer cancel()
			p.onEnsure = func(target Target) error {
				if !target.Expires.IsZero() {
					cancel()
					return context.Canceled
				}
				return nil
			}
			require.ErrorIs(t, s.deliver(other, job), context.Canceled)
			p.onEnsure = nil
			return ErrUnavailable
		}
		require.NoError(t, s.deliver(ctx, job))
		want := []lines.Item{{Code: "LAB", Name: "测试线路", Status: "pending"}}
		sub := checkProgress(t, pool, o.ID, "processing", want)
		require.True(t, sub.ExpiresAt.Valid)
		require.True(t, p.bound["LAB"].Expires.IsZero())
		_, err = s.Issue(ctx, user, sub.ID)
		require.ErrorIs(t, err, ErrDisabled)

		p.calls = nil
		require.NoError(t, s.deliver(ctx, job))
		require.Len(t, p.calls, 1)
		require.True(t, p.calls[0].Expires.Equal(sub.ExpiresAt.Time))
		want[0].Status = "ready"
		checkProgress(t, pool, o.ID, "delivered", want)
		url, err := s.Issue(ctx, user, sub.ID)
		require.NoError(t, err)
		token := strings.TrimPrefix(url, "/sub/")
		_, err = s.Download(ctx, token)
		require.NoError(t, err)
		// Equal binding counts cannot substitute another line for LAB.
		p.bound["OTHER"] = p.bound["LAB"]
		delete(p.bound, "LAB")
		_, err = s.Download(ctx, token)
		require.ErrorIs(t, err, ErrUnavailable)
		p.bound["LAB"] = p.bound["OTHER"]
		delete(p.bound, "OTHER")
		// A delivered version alone cannot authorize an incomplete snapshot.
		execFixture(t, pool, "UPDATE subscriptions SET line_snapshot=$2 WHERE id=$1", sub.ID, o.LineSnapshot)
		_, err = s.Issue(ctx, user, sub.ID)
		require.ErrorIs(t, err, ErrUnavailable)
		_, err = s.Download(ctx, token)
		require.ErrorIs(t, err, ErrUnavailable)
	})
}

func TestReplayConfirmsAppliedLines(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, user, p := setup(t, pool)
		o, err := s.Create(ctx, Purchase{Owner: user, Plan: "duo", Kind: "purchase", Request: rand.Text()})
		require.NoError(t, err)
		o, err = s.payForTest(ctx, o.ID, user)
		require.NoError(t, err)
		job := Deliver{Order: o.ID, Version: 1}
		// Commit JP at the simulated panel, then interrupt the worker before
		// it can record the result. A replay must only activate US.
		first, cancel := context.WithCancel(ctx)
		defer cancel()
		p.onEnsure = func(target Target) error {
			if target.Line == "US" && !target.Expires.IsZero() {
				cancel()
				return context.Canceled
			}
			return nil
		}
		require.ErrorIs(t, s.deliver(first, job), context.Canceled)
		require.False(t, p.bound["JP"].Expires.IsZero())
		require.True(t, p.bound["US"].Expires.IsZero())
		// A legacy worker could leave the pre-provisioning success on US
		// while JP was still marked failed. Read-back takes precedence.
		snapshot, err := lines.Encode([]lines.Item{
			{Code: "JP", Name: "日本", Status: "failed"},
			{Code: "US", Name: "美国", Status: "ready"},
		})
		require.NoError(t, err)
		execFixture(t, pool, "UPDATE orders SET line_snapshot=$2 WHERE id=$1", o.ID, snapshot)
		execFixture(t, pool, "UPDATE subscriptions SET line_snapshot=$2 WHERE id=$1", o.SubscriptionID.String, snapshot)
		p.calls, p.onEnsure = nil, nil
		require.NoError(t, s.deliver(ctx, job))
		require.Len(t, p.calls, 1)
		require.Equal(t, "US", p.calls[0].Line)
		require.True(t, p.calls[0].Expires.Equal(p.bound["JP"].Expires))
		checkProgress(t, pool, o.ID, "delivered", []lines.Item{
			{Code: "JP", Name: "日本", Status: "ready"},
			{Code: "US", Name: "美国", Status: "ready"},
		})
	})
}

func TestThreeLinesKeepOriginalBindings(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, user, p := setup(t, pool)
		panel := uuid.NewString()
		execFixture(t, pool, `INSERT INTO managed_panels(id,name,origin,has_base_path,credentials,enabled)
		  VALUES ($1,'test','https://example.invalid',false,$2,true)`, panel, make([]byte, 32))
		execFixture(t, pool, "INSERT INTO service_lines(code,name,panel_id,inbound_id) VALUES ('LAB','演示',$1,42)", panel)
		execFixture(t, pool, "DELETE FROM plan_lines WHERE plan_id='duo'")
		execFixture(t, pool, `INSERT INTO plan_lines(plan_id,line_code,position)
		  VALUES ('duo','JP',3),('duo','LAB',1),('duo','US',2)`)
		buy := Purchase{Owner: user, Plan: "duo", Kind: "purchase", Request: rand.Text(), Revision: "1"}
		o, err := s.Create(ctx, buy)
		require.NoError(t, err)
		want := []lines.Item{
			{Code: "LAB", Name: "演示", PanelID: panel, InboundID: 42, Status: "pending"},
			{Code: "US", Name: "美国", Status: "pending"},
			{Code: "JP", Name: "日本", Status: "pending"},
		}
		// The catalog removes an old mapping and renames a line before payment.
		execFixture(t, pool, "DELETE FROM plan_lines WHERE plan_id='duo' AND line_code<>'JP'")
		execFixture(t, pool, "UPDATE service_lines SET panel_id=NULL,inbound_id=NULL,enabled=false WHERE code='LAB'")
		execFixture(t, pool, "UPDATE service_lines SET name='新名称' WHERE code='JP'")
		execFixture(t, pool, "UPDATE plans SET revision=revision+1 WHERE id='duo'")
		same, err := s.Create(ctx, buy)
		require.NoError(t, err)
		require.Equal(t, o.ID, same.ID)
		buy.Request = rand.Text()
		_, err = s.Create(ctx, buy)
		require.ErrorIs(t, err, ErrPlanChanged)
		buy.Revision = "2"
		changed, err := s.Create(ctx, buy)
		require.NoError(t, err)
		items, err := lines.Decode(changed.LineSnapshot)
		require.NoError(t, err)
		require.Equal(t, []lines.Item{{Code: "JP", Name: "新名称", Status: "pending"}}, items)

		o, err = s.payForTest(ctx, o.ID, user)
		require.NoError(t, err)
		checkProgress(t, pool, o.ID, "processing", want)
		// Fail only at activation. The automatic retry must skip both
		// already active lines and must not restart the term.
		p.onEnsure = func(t Target) error {
			if t.Line == "LAB" && !t.Expires.IsZero() {
				return ErrUnavailable
			}
			return nil
		}
		job := Deliver{Order: o.ID, Version: 1}
		require.NoError(t, s.deliver(ctx, job))
		require.Len(t, p.calls, 6)
		want[0].Status, want[1].Status, want[2].Status = "failed", "ready", "ready"
		sub := checkProgress(t, pool, o.ID, "partial", want)
		require.True(t, sub.ExpiresAt.Valid)
		require.Zero(t, sub.DeliveredVersion)
		p.calls, p.onEnsure = nil, nil
		job.Attempt++
		require.NoError(t, s.deliver(ctx, job))
		require.Equal(t, []Target{{
			Subscriber: sub.ID, Line: "LAB", PanelID: panel, InboundID: 42,
			Version: 1, Quota: sub.QuotaBytes, Expires: sub.ExpiresAt.Time,
		}}, p.calls)
		want[0].Status = "ready"
		active := checkProgress(t, pool, o.ID, "delivered", want)
		require.Equal(t, sub.ExpiresAt, active.ExpiresAt)
		require.Equal(t, active.Version, active.DeliveredVersion)

		for _, kind := range []string{"renew", "topup"} {
			buy.Request, buy.Kind, buy.Target = rand.Text(), kind, active.ID
			increase, err := s.Create(ctx, buy)
			require.NoError(t, err)
			require.Equal(t, o.LineSnapshot, increase.LineSnapshot)
			_, err = s.payForTest(ctx, increase.ID, user)
			require.NoError(t, err)
			want[0].Status, want[1].Status, want[2].Status = "pending", "pending", "pending"
			sub = checkProgress(t, pool, increase.ID, "processing", want)
			require.Equal(t, active.Version+1, sub.Version)
			p.calls, p.offline = nil, "US"
			require.NoError(t, s.deliver(ctx, job))
			require.Empty(t, p.calls)
			job = Deliver{Order: increase.ID, Version: sub.Version}
			require.NoError(t, s.deliver(ctx, job))
			require.Len(t, p.calls, 3)
			require.Equal(t, lineTargets(sub, want), p.calls)
			want[0].Status, want[1].Status, want[2].Status = "ready", "failed", "ready"
			checkProgress(t, pool, increase.ID, "partial", want)
			_, err = s.Retry(ctx, user, increase.ID, "retry missing line")
			require.NoError(t, err)
			p.calls, p.offline = nil, ""
			job.Attempt = 2
			require.NoError(t, s.deliver(ctx, job))
			require.Equal(t, []Target{{
				Subscriber: sub.ID, Line: "US", Version: sub.Version, Quota: sub.QuotaBytes, Expires: sub.ExpiresAt.Time,
			}}, p.calls)
			want[1].Status = "ready"
			active = checkProgress(t, pool, increase.ID, "delivered", want)
			require.Equal(t, sub.Version, active.DeliveredVersion)
		}
		count(t, s, "subscriptions", 1)
		count(t, s, "entitlements", 3)
	})
}
