// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"bytes"
	"context"
	"crypto/rand"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/adapters/xui"
	"subkite.local/subscriptions/internal/auth"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/httpapi"
	"subkite.local/subscriptions/internal/panels"
	"subkite.local/subscriptions/internal/testdb"
)

type inventoryReader struct{}

func (inventoryReader) Status(context.Context, string, string) (xui.Snapshot, error) {
	panic("inventory sync must not run a status check")
}

func (inventoryReader) Inventory(context.Context, string, string) (xui.Inventory, error) {
	return xui.Inventory{
		Nodes: []xui.Node{
			{ID: 1, Name: "测试节点", Enabled: true, Status: "offline"},
			{ID: 2, Name: "停用节点", Enabled: false, Status: "online"},
		},
		Inbounds: []xui.Inbound{
			{ID: 10, NodeID: 0, Enabled: true, Protocol: "vless", Port: 443, Remark: "主控本机"},
			{ID: 11, NodeID: 1, Enabled: true, Protocol: "vless", Port: 8443, Remark: "测试入站"},
			{ID: 12, NodeID: 2, Enabled: true, Protocol: "vless", Port: 7443},
			{ID: 13, NodeID: 1, Enabled: false, Protocol: "vless", Port: 6443},
			{ID: 14, NodeID: -1, Enabled: true, Protocol: "vless", Port: 5443},
		},
	}, nil
}

// Only the fixture service can open the credentials, and its reader is local.
// The HTTP service simulates a lost key so even a valid sync cannot dial a panel.
func inventoryFixture(t *testing.T, pool *db.DB, input contract.PanelInput) (*browser, contract.Panel, func() contract.Panel) {
	t.Helper()
	ctx := t.Context()
	key, err := pool.AppSecret(ctx)
	require.NoError(t, err)
	alternate := bytes.Clone(key)
	alternate[0] ^= 1
	origin := serveTestSite(t, httpapi.NewAdmin(pool, auth.NewStaff(pool, false), nil, alternate))
	admin := newBrowser(t, origin)
	actor := fetch[contract.User](t, admin, "POST", "/api/setup", contract.SetupRequest{
		Email: "operator@example.test", Password: rand.Text(),
	})
	service := panels.New(pool, key, inventoryReader{})
	p, err := service.Save(ctx, actor.ID, "", input)
	require.NoError(t, err)
	return admin, p, func() contract.Panel {
		t.Helper()
		synced, err := service.Sync(ctx, actor.ID, p.ID, p.Revision)
		require.NoError(t, err)
		require.NotNil(t, synced.Inventory)
		require.Equal(t, contract.InventoryReady, synced.Inventory.Status)
		require.Equal(t, p.Revision+1, synced.Revision)
		return synced
	}
}

func TestPanelInventoryHTTP(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		in := panelInput()
		admin, panel, seed := inventoryFixture(t, pool, in)
		path := panelsPath + "/" + panel.ID
		private := []string{*in.Token, "private-prefix", "credentials", "baseUrl"}
		read := func() contract.PanelInventory {
			t.Helper()
			return ticketResponse[contract.PanelInventory](t, admin.request(t, "GET", path+"/inventory", nil, 200), private...)
		}
		require.Nil(t, panel.Inventory)
		empty := contract.PanelInventory{PanelID: panel.ID, Revision: panel.Revision, Nodes: []contract.PanelNode{}, Inbounds: []contract.PanelInbound{}}
		require.Equal(t, empty, read())

		user := newBrowser(t, userOrigin(t, pool))
		register(t, user)
		for _, tc := range []struct {
			client *browser
			status int
		}{{newBrowser(t, admin.origin), 401}, {supportBrowser(t, admin, user.origin), 403}, {user, 404}} {
			tc.client.request(t, "GET", path+"/inventory", nil, tc.status)
			tc.client.request(t, "POST", path+"/sync", contract.PanelCheck{Revision: panel.Revision}, tc.status)
		}
		missing := panelsPath + "/" + uuid.NewString()
		admin.request(t, "GET", missing+"/inventory", nil, 404)
		admin.request(t, "POST", missing+"/sync", contract.PanelCheck{Revision: 1}, 404)
		for _, body := range []any{map[string]any{}, contract.PanelCheck{Revision: -1}, contract.PanelCheck{Revision: 1 << 31},
			map[string]any{"revision": panel.Revision, "token": rand.Text()}} {
			admin.request(t, "POST", path+"/sync", body, 400)
		}

		ready := seed()
		require.Equal(t, 2, ready.Inventory.NodeCount)
		require.Equal(t, 5, ready.Inventory.InboundCount)
		_, err := time.Parse(time.RFC3339, ready.Inventory.SyncedAt)
		require.NoError(t, err)
		raw := admin.request(t, "GET", panelsPath, nil, 200)
		require.Equal(t, []contract.Panel{ready}, ticketResponse[[]contract.Panel](t, raw, append(private, "测试入站", "测试节点")...))
		stale := admin.request(t, "POST", path+"/sync", contract.PanelCheck{Revision: panel.Revision}, 409)
		require.Equal(t, "panel_conflict", ticketResponse[contract.Error](t, stale).Code)
		items := read()
		require.Equal(t, ready.ID, items.PanelID)
		require.Equal(t, ready.Revision, items.Revision)
		require.Len(t, items.Nodes, 2)
		require.Equal(t, contract.PanelNode{ID: 1, Name: "测试节点", Enabled: true, Status: contract.NodeOffline}, items.Nodes[0])
		require.Len(t, items.Inbounds, 5)
		require.Equal(t, contract.PanelInbound{ID: 11, NodeID: 1, Enabled: true, Protocol: "vless", Port: 8443, Remark: "测试入站", Selectable: true}, items.Inbounds[1])
		for i, item := range items.Inbounds {
			require.Equal(t, i < 2, item.Selectable, "inbound %d", item.ID)
		}

		raw = admin.request(t, "POST", path+"/sync", contract.PanelCheck{Revision: ready.Revision}, 200)
		failed := ticketResponse[contract.Panel](t, raw, private...)
		require.Equal(t, ready.Revision+1, failed.Revision)
		require.NotNil(t, failed.Inventory)
		require.Equal(t, contract.InventoryKeyError, failed.Inventory.Status)
		require.Equal(t, ready.Inventory.SyncedAt, failed.Inventory.SyncedAt)
		require.Equal(t, ready.Inventory.NodeCount, failed.Inventory.NodeCount)
		require.Equal(t, ready.Inventory.InboundCount, failed.Inventory.InboundCount)
		_, err = time.Parse(time.RFC3339, failed.Inventory.AttemptedAt)
		require.NoError(t, err)
		items.Revision = failed.Revision
		for i := range items.Inbounds {
			items.Inbounds[i].Selectable = false
		}
		require.Equal(t, items, read())
		audit := searchAudit(t, admin, map[string]string{"action": "panel.synced", "subject": panel.ID})
		require.Len(t, audit.Items, 2)
		require.Equal(t, "key_error", audit.Items[0].Detail)
		require.Equal(t, "ready", audit.Items[1].Detail)

		disabled := fetch[contract.Panel](t, admin, "POST", path, contract.PanelInput{
			Name: panel.Name, Enabled: new(false), Revision: &failed.Revision, Reason: "停用测试面板",
		})
		require.Nil(t, disabled.Inventory)
		raw = admin.request(t, "POST", path+"/sync", contract.PanelCheck{Revision: disabled.Revision}, 409)
		require.Equal(t, "panel_disabled", ticketResponse[contract.Error](t, raw).Code)
		empty.Revision = disabled.Revision
		require.Equal(t, empty, read())
	})
}

func TestPanelInventoryLineBindings(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin, panel, seed := inventoryFixture(t, pool, panelInput())
		reject := func(path string, body map[string]any, status int, code string) {
			t.Helper()
			raw := admin.request(t, "POST", path, body, status)
			require.Equal(t, code, ticketResponse[contract.Error](t, raw).Code)
		}
		manual := lineInput("MANUAL", "手动登记")
		manual["panelId"], manual["inboundId"] = panel.ID, 99
		legacy := fetch[contract.AdminLine](t, admin, "POST", linesPath, manual)
		require.Equal(t, 99, legacy.InboundID)
		ready := seed()
		create := lineInput("SYNC", "按资源登记")
		create["panelId"], create["inboundId"] = panel.ID, 11
		reject(linesPath, create, 409, "line_conflict")
		create["panelRevision"] = 0
		reject(linesPath, create, 400, "invalid_binding")
		create["panelRevision"] = panel.Revision
		reject(linesPath, create, 409, "line_conflict")
		create["panelRevision"] = ready.Revision
		for _, id := range []int{12, 13, 14, 98} {
			create["inboundId"] = id
			reject(linesPath, create, 409, "invalid_binding")
		}
		create["inboundId"] = 11
		line := fetch[contract.AdminLine](t, admin, "POST", linesPath, create)
		require.Equal(t, panel.ID, line.PanelID)
		require.Equal(t, 11, line.InboundID)

		// Missing from the new snapshot: keep the existing mapping on a
		// rename, but require a current snapshot revision to replace it.
		path := linesPath + "/" + legacy.Code
		manual["revision"], manual["name"] = legacy.Revision, "保留原映射"
		renamed := fetch[contract.AdminLine](t, admin, "POST", path, manual)
		require.Equal(t, legacy.InboundID, renamed.InboundID)
		manual["revision"], manual["inboundId"] = renamed.Revision, 10
		reject(path, manual, 409, "line_conflict")
		require.Equal(t, renamed, adminLine(t, admin, legacy.Code))
		manual["panelRevision"] = ready.Revision
		bound := fetch[contract.AdminLine](t, admin, "POST", path, manual)
		require.Equal(t, 10, bound.InboundID)

		panelPath := panelsPath + "/" + panel.ID
		failed := fetch[contract.Panel](t, admin, "POST", panelPath+"/sync", contract.PanelCheck{Revision: ready.Revision})
		// The released inbound is free, but the retained inventory is read-only.
		release := lineInput(line.Code, line.Name)
		release["revision"] = line.Revision
		free := fetch[contract.AdminLine](t, admin, "POST", linesPath+"/"+line.Code, release)
		require.Empty(t, free.PanelID)
		manual["revision"], manual["panelRevision"], manual["inboundId"] = bound.Revision, failed.Revision, line.InboundID
		reject(path, manual, 409, "invalid_binding")
		require.Equal(t, bound, adminLine(t, admin, legacy.Code))
		admin.request(t, "POST", panelPath, contract.PanelInput{
			Name: panel.Name, Enabled: new(false), Revision: &failed.Revision, Reason: "停用测试面板",
		}, 200)
		delete(manual, "panelRevision")
		reject(path, manual, 409, "invalid_binding")
		manual["name"], manual["inboundId"] = "停用后保留", bound.InboundID
		kept := fetch[contract.AdminLine](t, admin, "POST", path, manual)
		require.Equal(t, panel.ID, kept.PanelID)
		require.Equal(t, bound.InboundID, kept.InboundID)
		manual["revision"], manual["panelId"], manual["inboundId"] = kept.Revision, "", 0
		unbound := fetch[contract.AdminLine](t, admin, "POST", path, manual)
		require.Empty(t, unbound.PanelID)
		require.Zero(t, unbound.InboundID)
	})
}
