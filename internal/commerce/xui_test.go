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
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/adapters/xui"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/lines"
	"subkite.local/subscriptions/internal/panels"
	"subkite.local/subscriptions/internal/store"
	"subkite.local/subscriptions/internal/testdb"
)

type testRemote struct {
	current                           xui.ClientTarget
	writes                            []xui.ClientTarget
	failPrepare, failInspect, badLink bool
	loseResponse, missingStats        bool
	usage                             int64
	onLink                            func()
}

func (*testRemote) Status(context.Context, string, string) (xui.Snapshot, error) {
	panic("unexpected status")
}
func (*testRemote) Inventory(context.Context, string, string) (xui.Inventory, error) {
	return xui.Inventory{Nodes: []xui.Node{{ID: 1, Enabled: true, Status: "online"}}, Inbounds: []xui.Inbound{
		{ID: 1, NodeID: 1, Protocol: "vless", Port: 8001, Enabled: true},
		{ID: 2, Protocol: "vless", Port: 8002, Enabled: true},
	}}, nil
}

func (f *testRemote) InspectClient(_ context.Context, _, _ string, t xui.ClientTarget) (xui.ClientState, error) {
	if f.failInspect {
		return xui.ClientState{}, errors.New("private panel error")
	}
	c := f.current
	return xui.ClientState{Exists: c.UUID != "", Enabled: c.Enabled, UsageKnown: !f.missingStats, Uploaded: f.usage / 2, Downloaded: f.usage - f.usage/2, InboundIDs: c.InboundIDs,
		Matches: c.UUID == t.UUID && c.Email == t.Email && c.SubID == t.SubID && c.Enabled == t.Enabled && c.ExpiryMS == t.ExpiryMS && c.Quota == t.Quota && slices.Equal(c.InboundIDs, t.InboundIDs)}, nil
}

func (f *testRemote) EnsureClient(ctx context.Context, base, key string, t xui.ClientTarget) (xui.ClientState, error) {
	if t.ExistingOnly && f.current.UUID == "" {
		return xui.ClientState{}, ErrConflict
	}
	if f.current.UUID != "" && (t.UUID != f.current.UUID || t.SubID != f.current.SubID || t.Email != f.current.Email) {
		return xui.ClientState{}, ErrConflict
	}
	f.writes = append(f.writes, t)
	f.current = t
	if f.loseResponse {
		f.loseResponse = false
		return xui.ClientState{}, errors.New("lost response")
	}
	if f.failPrepare {
		f.failPrepare = false
		f.current.InboundIDs = t.InboundIDs[:1]
		v, _ := f.InspectClient(ctx, base, key, t)
		return v, errors.New("unconfirmed write")
	}
	return f.InspectClient(ctx, base, key, t)
}

func (f *testRemote) ClientLinks(ctx context.Context, base, key string, t xui.ClientTarget) ([]string, error) {
	if f.onLink != nil {
		f.onLink()
	}
	got, err := f.InspectClient(ctx, base, key, t)
	if err != nil || !got.Matches || !got.Enabled {
		return nil, ErrDisabled
	}
	if f.badLink {
		return []string{"private", "invalid"}, nil
	}
	return []string{"vless://" + t.UUID + "@one.example.test:8001?type=tcp&security=tls#private",
		"vless://" + t.UUID + "@two.example.test:8002?type=tcp&security=tls#private"}, nil
}

type testOrder struct {
	*Service
	owner, admin, panel string
	remote              *testRemote
	order               store.Order
}

func checkout(t *testing.T, pool *db.DB) testOrder {
	t.Helper()
	s, user, _ := setup(t, pool)
	ctx := t.Context()
	actor := uuid.NewString()
	execFixture(t, pool, "INSERT INTO users(id,email,password_hash,role) VALUES($1,'operator@example.test','locked','admin')", actor)
	fake := &testRemote{}
	p := panels.New(pool, s.key, fake)
	panel, err := p.Save(ctx, actor, "", contract.PanelInput{Name: "演示", BaseURL: new("https://example.test/test/"), Token: new(rand.Text()), Enabled: new(true), Reason: "测试", Revision: new(0)})
	require.NoError(t, err)
	_, err = p.Sync(ctx, actor, panel.ID, panel.Revision)
	require.NoError(t, err)
	// Different display and inbound order. Every line shares the same client.
	execFixture(t, pool, "UPDATE service_lines SET panel_id=$1,inbound_id=CASE WHEN code='JP' THEN 2 ELSE 1 END", panel.ID)
	o, err := s.Create(ctx, Purchase{Owner: user, Plan: "duo", Request: rand.Text(), Kind: "purchase"})
	require.NoError(t, err)
	s.EnableXUITest(panel.ID, fake)
	return testOrder{s, user, actor, panel.ID, fake, o}
}
func (c testOrder) approveOrder(t *testing.T) string {
	t.Helper()
	o, err := c.Grant(t.Context(), c.admin, c.order.ID, "测试订单", true)
	require.NoError(t, err)
	require.True(t, o.XuiDelivery)
	require.Equal(t, "processing", o.Status)
	return o.SubscriptionID.String
}
func (c testOrder) getSub(t *testing.T, id string) store.Subscription {
	t.Helper()
	sub, err := store.New(c.pool).FindSubscription(t.Context(), id)
	require.NoError(t, err)
	return sub
}
func (c testOrder) syncNow(t *testing.T, id string) {
	t.Helper()
	execFixture(t, c.pool, "UPDATE xui_clients SET next_check=0 WHERE subscription_id=$1", id)
	require.NoError(t, c.syncOne(t.Context(), id))
}

func TestXUISharedClientAndDownload(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		c, ctx := checkout(t, pool), t.Context()
		subID := c.approveOrder(t)
		job := Deliver{Order: c.order.ID, Version: 1}
		require.NoError(t, c.deliver(ctx, job))
		require.NoError(t, c.deliver(ctx, job))
		require.Len(t, c.remote.writes, 2)
		prep, active := c.remote.writes[0], c.remote.writes[1]
		require.False(t, prep.Enabled)
		require.Zero(t, prep.ExpiryMS)
		require.True(t, active.Enabled && active.ExistingOnly && active.ExpiryMS > 0)
		require.True(t, active.UUID == prep.UUID && active.SubID == prep.SubID)
		require.Equal(t, []int{2, 1}, active.InboundIDs)
		sub := c.getSub(t, subID)
		require.Equal(t, sub.QuotaBytes, active.Quota)
		require.Equal(t, "active", SubscriptionStatus(sub, time.Now()))
		count(t, c.Service, "xui_clients", 1)
		count(t, c.Service, "demo_bindings", 0)
		var boxed []byte
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT identity_box FROM xui_clients").Scan(&boxed))
		require.False(t, strings.Contains(string(boxed), active.UUID) || strings.Contains(string(boxed), active.SubID))
		path, err := c.Issue(ctx, c.owner, sub.ID)
		require.NoError(t, err)
		token := strings.TrimPrefix(path, "/sub/")
		sub, err = c.Download(ctx, token)
		require.NoError(t, err)
		payload, err := c.TestProfile(ctx, token, sub, "")
		require.NoError(t, err)
		require.True(t, strings.Index(string(payload), "two.example") < strings.Index(string(payload), "one.example"))
		require.False(t, strings.Contains(string(payload), "private"))
		payload, err = c.TestProfile(ctx, token, sub, "base64")
		require.NoError(t, err)
		decoded, err := base64.StdEncoding.DecodeString(string(payload))
		require.NoError(t, err)
		require.Equal(t, 2, len(strings.Split(string(decoded), "\n")))
		c.remote.badLink = true
		_, err = c.TestProfile(ctx, token, sub, "")
		require.ErrorIs(t, err, ErrUnavailable)
		c.remote.badLink = false
		c.remote.onLink = func() { require.NoError(t, c.RevokeLink(ctx, c.owner, sub.ID, sub.LinkRevision)) }
		payload, err = c.TestProfile(ctx, token, sub, "")
		require.ErrorIs(t, err, sql.ErrNoRows)
		require.Empty(t, payload)
	})
}

func TestXUIPartialAndRenewal(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		c, ctx := checkout(t, pool), t.Context()
		id := c.approveOrder(t)
		c.remote.failPrepare = true
		job := Deliver{Order: c.order.ID, Version: 1}
		require.NoError(t, c.deliver(ctx, job))
		sub := c.getSub(t, id)
		require.False(t, sub.ExpiresAt.Valid)
		rows, err := lines.Decode(sub.LineSnapshot)
		require.NoError(t, err)
		require.Equal(t, "ready", rows[0].Status)
		require.Equal(t, "failed", rows[1].Status)
		_, err = c.Issue(ctx, c.owner, id)
		require.ErrorIs(t, err, ErrDisabled)
		s, err := New(pool, c.Service.panel, c.key, false)
		require.NoError(t, err)
		job.Attempt = 1
		require.Error(t, s.deliver(ctx, job))
		require.Len(t, c.remote.writes, 1)
		s.EnableXUITest(c.panel, c.remote)
		require.NoError(t, s.deliver(ctx, job))
		require.Len(t, c.remote.writes, 3)
		require.True(t, c.remote.writes[1].ForceApply)
		identity := c.remote.current
		for i, kind := range []string{"topup", "renew"} {
			before := c.getSub(t, id)
			o, err := s.Create(ctx, Purchase{Owner: c.owner, Plan: "duo", Target: id, Kind: kind, Request: rand.Text()})
			require.NoError(t, err)
			require.True(t, o.XuiDelivery)
			_, err = s.payForTest(ctx, o.ID, c.owner)
			require.ErrorIs(t, err, ErrDisabled)
			_, err = s.Grant(ctx, c.admin, o.ID, "审批测试", true)
			require.NoError(t, err)
			require.NoError(t, s.deliver(ctx, Deliver{Order: o.ID, Version: int32(i + 2)}))
			after := c.getSub(t, id)
			require.Equal(t, before.QuotaBytes+o.QuotaBytes, after.QuotaBytes)
			require.True(t, before.ExpiresAt.Time.AddDate(0, 0, int(o.Days)).Equal(after.ExpiresAt.Time))
			require.True(t, c.remote.current.UUID == identity.UUID && c.remote.current.SubID == identity.SubID)
			require.Equal(t, after.QuotaBytes, c.remote.current.Quota)
			require.Equal(t, after.ExpiresAt.Time.UnixMilli(), c.remote.current.ExpiryMS)
		}
		count(t, s, "xui_clients", 1)
		count(t, s, "entitlements", 3)
	})
}

func TestXUIAccessAndSharedUsage(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		c, ctx := checkout(t, pool), t.Context()
		id := c.approveOrder(t)
		require.NoError(t, c.deliver(ctx, Deliver{Order: c.order.ID, Version: 1}))
		c.remote.usage = 125
		c.syncNow(t, id)
		sub := c.getSub(t, id)
		require.EqualValues(t, 125, sub.UsedBytes)
		require.True(t, sub.UsageAt.Valid)
		_, err := c.Pause(ctx, c.admin, id, "暂停测试", true)
		require.NoError(t, err)
		c.remote.failInspect = true
		c.syncNow(t, id)
		require.True(t, c.getSub(t, id).XuiSyncPending)
		c.remote.failInspect = false
		c.syncNow(t, id)
		require.False(t, c.remote.current.Enabled)
		require.False(t, c.getSub(t, id).XuiSyncPending)
		_, err = c.Pause(ctx, c.admin, id, "恢复测试", false)
		require.NoError(t, err)
		_, err = c.Issue(ctx, c.owner, id)
		require.ErrorIs(t, err, ErrDisabled)
		c.syncNow(t, id)
		require.True(t, c.remote.current.Enabled)
		c.remote.current.Enabled = false
		c.syncNow(t, id)
		c.syncNow(t, id)
		require.False(t, c.remote.current.Enabled, "an external disable must survive polling retries")
		c.remote.current.Enabled = true
		c.remote.usage = 90
		c.syncNow(t, id)
		sub = c.getSub(t, id)
		require.True(t, sub.UsageReview)
		require.EqualValues(t, 125, sub.UsedBytes)
		require.False(t, c.remote.current.Enabled)
		require.True(t, sub.Paused)
		_, err = c.Pause(ctx, c.admin, id, "读数未恢复", false)
		require.ErrorIs(t, err, ErrDisabled)
		c.remote.usage = 130
		c.syncNow(t, id)
		sub = c.getSub(t, id)
		require.True(t, sub.Paused && !sub.UsageReview && !c.remote.current.Enabled)
		_, err = c.Pause(ctx, c.admin, id, "已核对恢复", false)
		require.NoError(t, err)
		c.syncNow(t, id)
		require.True(t, c.remote.current.Enabled)
		c.remote.usage = sub.QuotaBytes
		c.syncNow(t, id)
		require.Equal(t, "exhausted", SubscriptionStatus(c.getSub(t, id), time.Now()))
		require.False(t, c.remote.current.Enabled)
	})
}

func TestXUIDeliveryApprovalGuards(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		c, ctx := checkout(t, pool), t.Context()
		c.EnableXUITest(uuid.NewString(), c.remote)
		_, err := c.Grant(ctx, c.admin, c.order.ID, "核对主控", true)
		require.ErrorIs(t, err, ErrDisabled)
		c.EnableXUITest(c.panel, c.remote)
		execFixture(t, pool, "UPDATE managed_panels SET inventory_summary=$1", `{"status":"timeout"}`)
		_, err = c.Grant(ctx, c.admin, c.order.ID, "清单过期", true)
		require.ErrorIs(t, err, ErrDisabled)
		count(t, c.Service, "payment_events", 0)
		count(t, c.Service, "xui_clients", 0)
		execFixture(t, pool, "UPDATE managed_panels SET inventory_summary=$1", `{"status":"ready"}`)
		var first, second error
		done := make(chan struct{})
		go func() { defer close(done); _, first = c.Grant(ctx, c.admin, c.order.ID, "并发一", true) }()
		_, second = c.Grant(ctx, c.admin, c.order.ID, "并发二", true)
		<-done
		require.True(t, (first == nil) != (second == nil))
		count(t, c.Service, "payment_events", 0)
		count(t, c.Service, "xui_clients", 1)
		count(t, c.Service, "river_job", 1)
		require.Empty(t, c.remote.writes)
	})
}
