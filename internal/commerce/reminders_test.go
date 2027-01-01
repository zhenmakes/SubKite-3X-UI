// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"crypto/rand"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/reminders"
	"subkite.local/subscriptions/internal/testdb"
)

func enableReminderMail(t *testing.T, pool *db.DB, owner string) {
	t.Helper()
	execFixture(t, pool, "UPDATE site_settings SET smtp_enabled=true,smtp_host='mail.example.test',smtp_from_address='sender@example.test' WHERE id=1")
	execFixture(t, pool, "UPDATE users SET email_verified_at=CURRENT_TIMESTAMP WHERE id=$1", owner)
	execFixture(t, pool, `INSERT INTO notification_preferences(owner_id,expiry_email,usage_email,usage_inbox,payment_email,payment_inbox,delivery_email)
        VALUES ($1,true,true,false,true,false,true)`, owner)
}

func reminderEvent(t *testing.T, pool *db.DB, resource, kind string, now time.Time) string {
	t.Helper()
	var id string
	require.NoError(t, pool.QueryRowContext(t.Context(), `SELECT id FROM reminder_events
        WHERE kind=$1 AND resource_id=$2 AND mail_pending`, kind, resource).Scan(&id))
	m, ok, err := reminders.Current(t.Context(), pool, id, now)
	require.NoError(t, err)
	require.True(t, ok, kind)
	require.NotEmpty(t, m.Detail)
	require.Equal(t, "test@example.test", m.To)
	return id
}

func staleReminder(t *testing.T, pool *db.DB, id string, now time.Time) {
	t.Helper()
	_, ok, err := reminders.Current(t.Context(), pool, id, now)
	require.NoError(t, err)
	require.False(t, ok)
}

func reminderCount(t *testing.T, pool *db.DB, resource, kind string, events, inbox int) {
	t.Helper()
	var gotEvents, gotInbox int
	require.NoError(t, pool.QueryRowContext(t.Context(), `SELECT
        (SELECT count(*) FROM reminder_events WHERE resource_id=$1 AND kind=$2),
        (SELECT count(*) FROM notifications WHERE resource_id=$1 AND kind=$2)`, resource, kind).Scan(&gotEvents, &gotInbox))
	require.Equal(t, events, gotEvents, kind)
	require.Equal(t, inbox, gotInbox, kind)
}

func TestReminderExpiryConcurrentAndRenewal(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		_, _, sub := usageFixture(t, pool)
		enableReminderMail(t, pool, sub.OwnerID)
		now := time.Now().UTC().Truncate(time.Second)
		expiry := now.Add(168 * time.Hour)
		execFixture(t, pool, "UPDATE subscriptions SET expires_at=$1 WHERE id=$2", expiry, sub.ID)
		require.NoError(t, reminders.CheckExpiry(ctx, pool, now.Add(-time.Second)))
		reminderCount(t, pool, sub.ID, "subscription.expiry_7", 0, 0)

		var wg sync.WaitGroup
		var results [6]error
		for i := range results {
			wg.Go(func() { results[i] = reminders.CheckExpiry(ctx, pool, now) })
		}
		wg.Wait()
		for _, err := range results {
			require.NoError(t, err)
		}
		reminderCount(t, pool, sub.ID, "subscription.expiry_7", 1, 1)
		first := reminderEvent(t, pool, sub.ID, "subscription.expiry_7", now)
		// Renew into a different seven-day window. The old recipient is unchanged.
		expiry = expiry.Add(time.Minute)
		execFixture(t, pool, "UPDATE subscriptions SET expires_at=$1 WHERE id=$2", expiry, sub.ID)
		staleReminder(t, pool, first, now.Add(time.Minute))
		require.NoError(t, reminders.CheckExpiry(ctx, pool, now.Add(time.Minute)))
		reminderCount(t, pool, sub.ID, "subscription.expiry_7", 2, 2)
		execFixture(t, pool, "UPDATE subscriptions SET paused=true WHERE id=$1", sub.ID)
		require.NoError(t, reminders.CheckExpiry(ctx, pool, expiry.Add(-72*time.Hour)))
		execFixture(t, pool, "UPDATE subscriptions SET paused=false WHERE id=$1", sub.ID)
		// Only the most urgent window should be sent after downtime.
		now = expiry.Add(-12 * time.Hour)
		for range 2 {
			require.NoError(t, reminders.CheckExpiry(ctx, pool, now))
		}
		reminderCount(t, pool, sub.ID, "subscription.expiry_3", 0, 0)
		reminderCount(t, pool, sub.ID, "subscription.expiry_1", 1, 1)
		last := reminderEvent(t, pool, sub.ID, "subscription.expiry_1", now)
		staleReminder(t, pool, last, expiry)
		require.NoError(t, reminders.CheckExpiry(ctx, pool, expiry))
		reminderCount(t, pool, sub.ID, "subscription.expiry_1", 1, 1)
	})
}

func TestReminderExpiryPagesAndDefaults(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		_, owner, _ := setup(t, pool)
		now := time.Now().UTC().Truncate(time.Second)
		// Cross the 64-item page boundary. A pending delivery, a paused
		// subscription and an expired one must not create any reminders.
		execFixture(t, pool, `WITH RECURSIVE seq(n) AS (
			SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n<68
		) INSERT INTO subscriptions(id,owner_id,plan_id,plan_name,quota_bytes,expires_at,delivered_version,paused)
		SELECT 'sub-'||CAST(n AS text),$1,'duo','Example',100,$2,
			CASE WHEN n=66 THEN 0 ELSE 1 END, n=67 FROM seq`, owner, now.Add(72*time.Hour))
		execFixture(t, pool, "UPDATE subscriptions SET expires_at=$1 WHERE id='sub-68'", now)
		for range 2 {
			require.NoError(t, reminders.CheckExpiry(ctx, pool, now))
		}
		var total, inbox, pending int
		require.NoError(t, pool.QueryRowContext(ctx, `SELECT
			(SELECT COUNT(*) FROM reminder_events),
			(SELECT COUNT(*) FROM notifications WHERE kind='subscription.expiry_3'),
			(SELECT COUNT(*) FROM reminder_events WHERE mail_pending)`).Scan(&total, &inbox, &pending))
		require.Equal(t, 65, total)
		require.Equal(t, total, inbox)
		require.Zero(t, pending)
	})
}

func TestReminderUsageTrustedAndReplay(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, admin, sub := usageFixture(t, pool)
		enableReminderMail(t, pool, sub.OwnerID)
		now := time.Now().UTC()
		at := now.Add(-time.Minute)
		report := func(jp, us string) {
			t.Helper()
			at = at.Add(time.Second)
			sample := usageInput(at, jp, us)
			for range 2 {
				_, err := s.ReportUsage(ctx, admin, sub.ID, sample)
				require.NoError(t, err)
			}
		}
		report("69", "10")
		report("90", "9") // A decreasing component invalidates the complete sample.
		reminderCount(t, pool, sub.ID, "subscription.usage_90", 0, 0)
		report("70", "10")
		report("79", "10")
		reminderCount(t, pool, sub.ID, "subscription.usage_80", 1, 0)
		lower := reminderEvent(t, pool, sub.ID, "subscription.usage_80", now)
		report("80", "10")
		staleReminder(t, pool, lower, now)
		reminderCount(t, pool, sub.ID, "subscription.usage_90", 1, 0)
		report("90", "10")
		reminderCount(t, pool, sub.ID, "subscription.exhausted", 1, 0)
		last := reminderEvent(t, pool, sub.ID, "subscription.exhausted", now)
		execFixture(t, pool, "UPDATE subscriptions SET quota_bytes=150 WHERE id=$1", sub.ID)
		staleReminder(t, pool, last, now)
		report("110", "10")
		reminderCount(t, pool, sub.ID, "subscription.usage_80", 2, 0)
	})
}

func TestReminderUsageRemoteJumpAndNewCycle(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		c, id := monthlyClient(t, pool)
		quota := c.getSub(t, id).QuotaBytes
		c.remote.usage = quota - quota/20
		c.syncNow(t, id)
		c.syncNow(t, id)
		reminderCount(t, pool, id, "subscription.usage_80", 0, 0)
		reminderCount(t, pool, id, "subscription.usage_90", 1, 1)
		makeResetDue(t, pool, id)
		c.remote.usage = quota
		c.syncNow(t, id)
		c.syncNow(t, id)
		reminderCount(t, pool, id, "subscription.exhausted", 0, 0)
		sub := c.getSub(t, id)
		require.Equal(t, quota, sub.CycleBaseBytes)
		c.remote.usage = sub.QuotaBytes - (sub.QuotaBytes-sub.CycleBaseBytes)/10
		c.syncNow(t, id)
		reminderCount(t, pool, id, "subscription.usage_90", 2, 2)
	})
}

func TestReminderPaymentAndDeliveryIndependent(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, owner, _ := setup(t, pool)
		enableReminderMail(t, pool, owner)
		o, err := s.Create(ctx, Purchase{Owner: owner, Plan: "duo", Kind: "purchase", Request: rand.Text()})
		require.NoError(t, err)
		execFixture(t, pool, "INSERT INTO alipay_settings(revision,sandbox) VALUES (2,true)")
		execFixture(t, pool, "INSERT INTO alipay_attempts(order_id,out_trade_no,revision) VALUES ($1,$2,2)", o.ID, rand.Text())
		for range 2 {
			_, err = s.payForTest(ctx, o.ID, owner)
			require.NoError(t, err)
		}
		reminderCount(t, pool, o.ID, "payment.applied", 1, 0)
		reminderCount(t, pool, o.ID, "delivery.delivered", 0, 0)
		payment := reminderEvent(t, pool, o.ID, "payment.applied", time.Now())
		message, ok, err := reminders.Current(ctx, pool, payment, time.Now())
		require.NoError(t, err)
		require.True(t, ok)
		require.Contains(t, message.Detail, "不涉及实际扣款")
		for range 2 {
			require.NoError(t, s.deliver(ctx, Deliver{Order: o.ID, Version: 1}))
		}
		reminderCount(t, pool, o.ID, "delivery.delivered", 1, 1)
		delivery := reminderEvent(t, pool, o.ID, "delivery.delivered", time.Now())
		staleReminder(t, pool, delivery, time.Now().Add(24*time.Hour))
	})
}

func TestReminderLiveOrderUsesPaymentSnapshot(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		c := autoFixture(t, pool)
		enableReminderMail(t, pool, c.owner)
		order := c.autoPurchase(t, "purchase", "")
		c.autoReceipt(t, order)()
		require.NoError(t, c.deliver(ctx, Deliver{Order: order.ID, Version: 1}))
		for _, kind := range []string{"payment.applied", "delivery.delivered"} {
			id := reminderEvent(t, pool, order.ID, kind, time.Now())
			m, ok, err := reminders.Current(ctx, pool, id, time.Now())
			require.NoError(t, err)
			require.True(t, ok)
			if kind == "payment.applied" {
				require.Contains(t, m.Detail, "付款已确认")
			}
			require.NotContains(t, m.Detail, "测试")
			require.NotContains(t, m.Detail, "模拟")
			require.NotContains(t, m.Detail, "沙箱")
			require.NotContains(t, m.Detail, order.ID)
		}
	})
}
