// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"crypto/rand"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/zhenmakes/paykoi"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/panels"
	"subkite.local/subscriptions/internal/store"
	"subkite.local/subscriptions/internal/testdb"
)

func autoFixture(t *testing.T, pool *db.DB) testOrder {
	t.Helper()
	c := checkout(t, pool)
	c.EnableXUIDelivery(c.panel, c.remote)
	c.SetPaymentOrigin(checkoutOrigin)
	execFixture(t, pool, "UPDATE plans SET auto_delivery=true,revision=revision+1 WHERE id='duo'")
	execFixture(t, pool, "INSERT INTO alipay_settings(revision,sandbox) VALUES (2,false)")
	return c
}

func (c testOrder) autoPurchase(t *testing.T, kind, target string) store.Order {
	t.Helper()
	o, err := c.Create(t.Context(), Purchase{Owner: c.owner, Plan: "duo", Kind: kind, Target: target, Request: rand.Text()})
	require.NoError(t, err)
	require.True(t, o.AutoDelivery && o.XuiDelivery)
	require.Equal(t, c.panel, o.AutoPanelID)
	return o
}

// HTTP signature checks are covered in tests/auto_plan_test.go. Here start
// after verification so we can pause and restart workers at each boundary.
func (c testOrder) autoReceipt(t *testing.T, o store.Order) func() store.Order {
	t.Helper()
	ctx := t.Context()
	ref := rand.Text()
	execFixture(t, c.pool, "INSERT INTO alipay_attempts(order_id,out_trade_no,revision) VALUES ($1,$2,2)", o.ID, ref)
	a, err := findAttempt(ctx, c.pool, o.ID)
	require.NoError(t, err)
	p := paykoi.Payment{OrderID: ref, TradeID: rand.Text(), Status: paykoi.StatusPaid, Amount: paykoi.Amount{Minor: o.AmountMinor, Currency: o.Currency}}
	return func() store.Order {
		t.Helper()
		got, err := c.settleAlipay(ctx, a, p)
		require.NoError(t, err)
		return got
	}
}

func TestAutomaticPaidDeliveryAndIncreases(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		c := autoFixture(t, pool)
		o := c.autoPurchase(t, "purchase", "")
		receive := c.autoReceipt(t, o)
		_, err := c.payForTest(ctx, o.ID, c.owner)
		require.ErrorIs(t, err, ErrDisabled)
		_, err = c.applyVerified(ctx, Receipt{provider: "stripe", live: true, Order: o.ID, Amount: o.AmountMinor, Currency: o.Currency, Transaction: rand.Text()})
		require.ErrorIs(t, err, ErrDisabled)
		count(t, c.Service, "payment_events", 0)

		// The listener can record the original payment during maintenance.
		// Only the authorized worker may deliver it, without a local fallback.
		c.EnableXUIDelivery("", nil)
		settled := receive()
		id := settled.SubscriptionID.String
		require.NotEmpty(t, id)
		require.Equal(t, id, receive().SubscriptionID.String)
		count(t, c.Service, "payment_events", 1)
		count(t, c.Service, "delivery_tasks", 1)
		job := Deliver{Order: o.ID, Version: 1}
		require.Error(t, c.deliver(ctx, job))
		c.EnableXUITest(c.panel, c.remote)
		require.Error(t, c.deliver(ctx, job))
		c.EnableXUIDelivery(uuid.NewString(), c.remote)
		require.Error(t, c.deliver(ctx, job))
		require.Empty(t, c.remote.writes)
		count(t, c.Service, "demo_bindings", 0)

		c.EnableXUIDelivery(c.panel, c.remote)
		c.remote.failPrepare = true
		require.NoError(t, c.deliver(ctx, job))
		require.False(t, c.getSub(t, id).ExpiresAt.Valid)
		job.Attempt++
		require.NoError(t, c.deliver(ctx, job))
		require.NoError(t, c.deliver(ctx, job))
		require.Len(t, c.remote.writes, 3)
		active := c.remote.current
		require.True(t, active.Enabled && active.UUID == c.remote.writes[0].UUID)
		require.Equal(t, []int{2, 1}, active.InboundIDs)
		require.True(t, c.getSub(t, id).AutoDelivery)

		// Catalog changes apply to new customers only.
		execFixture(t, pool, "UPDATE plans SET auto_delivery=false,revision=revision+1 WHERE id='duo'")
		execFixture(t, pool, "UPDATE service_lines SET inbound_id=NULL,panel_id=NULL")
		for _, kind := range []string{"renew", "topup"} {
			before := c.getSub(t, id)
			order := c.autoPurchase(t, kind, id)
			settle := c.autoReceipt(t, order)
			require.Equal(t, id, settle().SubscriptionID.String)
			require.Equal(t, id, settle().SubscriptionID.String)
			require.NoError(t, c.deliver(ctx, Deliver{Order: order.ID, Version: before.Version + 1}))
			sub := c.getSub(t, id)
			require.Equal(t, sub.Version, sub.DeliveredVersion)
			require.Equal(t, before.QuotaBytes+order.QuotaBytes, sub.QuotaBytes)
			require.True(t, before.ExpiresAt.Time.AddDate(0, 0, int(order.Days)).Equal(sub.ExpiresAt.Time))
			require.True(t, c.remote.current.UUID == active.UUID && c.remote.current.SubID == active.SubID)
			require.Equal(t, active.InboundIDs, c.remote.current.InboundIDs)
			require.Equal(t, sub.QuotaBytes, c.remote.current.Quota)
			require.Equal(t, sub.ExpiresAt.Time.UnixMilli(), c.remote.current.ExpiryMS)
		}
		count(t, c.Service, "xui_clients", 1)
		count(t, c.Service, "entitlements", 3)
		count(t, c.Service, "payment_events", 3)
		c.remote.usage = c.remote.current.Quota
		c.syncNow(t, id)
		require.False(t, c.remote.current.Enabled)
		require.Equal(t, "exhausted", SubscriptionStatus(c.getSub(t, id), time.Now()))
		_, err = c.Issue(ctx, c.owner, id)
		require.ErrorIs(t, err, ErrDisabled)
	})
}

func TestAutomaticModeAndEndpointGuards(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		c := autoFixture(t, pool)
		require.Nil(t, c.TestPanelOption(ctx))
		// Pending local orders cannot be promoted by an environment switch.
		_, err := c.Grant(ctx, c.admin, c.order.ID, "尝试切换交付", true)
		require.ErrorIs(t, err, ErrDisabled)
		local, err := c.Grant(ctx, c.admin, c.order.ID, "保留原模式", false)
		require.NoError(t, err)
		require.False(t, local.AutoDelivery || local.XuiDelivery)
		require.NoError(t, c.deliver(ctx, Deliver{Order: c.order.ID, Version: 1}))
		ext, err := c.Create(ctx, Purchase{Owner: c.owner, Plan: "duo", Kind: "renew", Target: local.SubscriptionID.String, Request: rand.Text()})
		require.NoError(t, err)
		require.False(t, ext.AutoDelivery || ext.XuiDelivery)
		o := c.autoPurchase(t, "purchase", "")
		_, err = c.Grant(ctx, c.admin, o.ID, "拒绝本地交付", false)
		require.ErrorIs(t, err, ErrDisabled)
		p := panels.New(pool, c.key, c.remote)
		var revision int
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT revision FROM managed_panels WHERE id=$1", c.panel).Scan(&revision))
		_, err = p.Save(ctx, c.admin, c.panel, contract.PanelInput{Revision: &revision, Name: "演示", Enabled: new(true), BaseURL: new("https://changed.example.test/"), Token: new(rand.Text()), Reason: "更换地址"})
		require.ErrorIs(t, err, panels.ErrInUse)
		var inv string
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT resources FROM panel_inventories WHERE panel_id=$1", c.panel).Scan(&inv))
		moved := strings.ReplaceAll(inv, "8002", "8003")
		require.NotEqual(t, inv, moved)
		execFixture(t, pool, "UPDATE panel_inventories SET resources=$1 WHERE panel_id=$2", moved, c.panel)
		_, err = c.Grant(ctx, c.admin, o.ID, "入站发生变化", true)
		require.ErrorIs(t, err, ErrUnavailable)
		_, err = c.CheckoutInEnvironment(ctx, o.ID, c.owner, "epusdt", true)
		require.ErrorIs(t, err, ErrUnavailable)
		execFixture(t, pool, "UPDATE panel_inventories SET resources=$1 WHERE panel_id=$2", inv, c.panel)
		c.EnableXUITest(c.panel, c.remote)
		_, err = c.Grant(ctx, c.admin, o.ID, "不能跨模式授权", true)
		require.ErrorIs(t, err, ErrDisabled)
		_, err = c.Create(ctx, Purchase{Owner: c.owner, Plan: "duo", Kind: "purchase", Request: rand.Text()})
		require.ErrorIs(t, err, ErrDisabled)
		count(t, c.Service, "xui_clients", 0)
		require.Empty(t, c.remote.writes)
	})
}

func TestAutomaticRollbackAndLatePayment(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		c := autoFixture(t, pool)
		o := c.autoPurchase(t, "purchase", "")
		receive := c.autoReceipt(t, o)
		_, err := c.Cancel(ctx, o.ID, c.owner)
		require.NoError(t, err)
		require.Equal(t, int32(1), receive().ReviewPending)
		count(t, c.Service, "xui_clients", 0)
		count(t, c.Service, "entitlements", 0)
		count(t, c.Service, "delivery_tasks", 0)
		pending := c.autoPurchase(t, "purchase", "")
		execFixture(t, pool, "INSERT INTO alipay_attempts(order_id,out_trade_no,revision) VALUES ($1,$2,1)", pending.ID, rand.Text())
		_, err = c.applyVerified(ctx, Receipt{provider: "alipay", live: true, Order: pending.ID, Transaction: rand.Text(), Currency: pending.Currency, Amount: pending.AmountMinor})
		require.ErrorIs(t, err, ErrDisabled)
		count(t, c.Service, "payment_events", 1)
		// Force failure after client binding and River insertion. The receipt
		// must remain retryable and no client or job may survive the rollback.
		paid := c.autoPurchase(t, "purchase", "")
		execFixture(t, pool, "INSERT INTO alipay_attempts(order_id,out_trade_no,revision) VALUES ($1,$2,2)", paid.ID, rand.Text())
		fail := "ALTER TABLE audit_log ADD CONSTRAINT fail_auto CHECK(action <> 'payment.applied')"
		if pool.SQLite() {
			fail = "CREATE TRIGGER fail_auto BEFORE INSERT ON audit_log WHEN NEW.action='payment.applied' BEGIN SELECT RAISE(ABORT,'test failure'); END"
		}
		execFixture(t, pool, fail)
		_, err = c.applyVerified(ctx, Receipt{provider: "alipay", live: true, Order: paid.ID, Transaction: rand.Text(), Currency: paid.Currency, Amount: paid.AmountMinor})
		require.Error(t, err)
		for _, table := range []string{"subscriptions", "xui_clients", "entitlements", "delivery_tasks", "river_job"} {
			count(t, c.Service, table, 0)
		}
		count(t, c.Service, "payment_events", 1)
		require.Empty(t, c.remote.writes)
	})
}
