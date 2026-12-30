// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package panels_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/adapters/xui"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/panels"
	"subkite.local/subscriptions/internal/testdb"
)

type inventoryReader func(context.Context, string, string) (xui.Inventory, error)

func (r inventoryReader) Inventory(ctx context.Context, base, token string) (xui.Inventory, error) {
	return r(ctx, base, token)
}

func (inventoryReader) Status(context.Context, string, string) (xui.Snapshot, error) {
	return xui.Snapshot{XrayState: "running", PanelVersion: "3.13.0"}, nil
}

func TestPanelInventoryLastCompleteSnapshot(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		in := samplePanel()
		calls := 0
		client := inventoryReader(func(_ context.Context, base, key string) (xui.Inventory, error) {
			calls++
			require.True(t, base == "https://example.test/ops" && key == *in.Token)
			switch calls {
			case 1:
				return xui.Inventory{
					Nodes: []xui.Node{{ID: 1, Name: "远端", Enabled: true, Status: "offline"}, {ID: 2, Status: "online"}},
					Inbounds: []xui.Inbound{
						{ID: 1, Protocol: "vless", Port: 10001, Enabled: true},
						{ID: 2, NodeID: 1, Protocol: "socks", Port: 10002, Enabled: true},
						{ID: 3, NodeID: 2, Protocol: "http", Port: 10003, Enabled: true},
						{ID: 4, NodeID: 1, Protocol: "trojan", Port: 10004},
						{ID: 5, NodeID: 99, Protocol: "unknown", Port: 10005, Enabled: true},
						{ID: 6, NodeID: -1, Protocol: "unknown", Port: 10006, Enabled: true},
					},
				}, nil
			case 2:
				return xui.Inventory{Nodes: []xui.Node{{ID: 99}}}, errors.New("private upstream error " + key)
			default:
				return xui.Inventory{}, nil
			}
		})
		s, admin := serviceWithReader(t, pool, client)
		p, err := s.Save(ctx, admin, "", in)
		require.NoError(t, err)
		empty, err := s.Inventory(ctx, p.ID)
		require.NoError(t, err)
		require.Equal(t, contract.PanelInventory{PanelID: p.ID, Revision: p.Revision, Nodes: []contract.PanelNode{}, Inbounds: []contract.PanelInbound{}}, empty)
		_, err = s.Sync(ctx, admin, p.ID, p.Revision+1)
		require.ErrorIs(t, err, panels.ErrConflict)
		require.Zero(t, calls)
		p, err = s.Sync(ctx, admin, p.ID, p.Revision)
		require.NoError(t, err)
		require.NotNil(t, p.Inventory)
		require.Equal(t, contract.InventoryReady, p.Inventory.Status)
		require.Equal(t, 2, p.Inventory.NodeCount)
		require.Equal(t, 6, p.Inventory.InboundCount)
		require.NotEmpty(t, p.Inventory.SyncedAt)
		require.NotEmpty(t, p.Inventory.AttemptedAt)
		require.Empty(t, p.CheckedAt)
		syncedAt := p.Inventory.SyncedAt

		// Read the persisted pair after recreation. Checks and renames retain it.
		key, err := pool.AppSecret(ctx)
		require.NoError(t, err)
		s = panels.New(pool, key, client)
		p, err = s.Check(ctx, admin, p.ID, p.Revision)
		require.NoError(t, err)
		p, err = s.Save(ctx, admin, p.ID, contract.PanelInput{Name: "新名称", Enabled: new(true), Revision: &p.Revision, Reason: "修改名称"})
		require.NoError(t, err)
		require.Equal(t, contract.PanelOnline, p.CheckStatus)
		require.NotNil(t, p.Inventory)
		require.Equal(t, syncedAt, p.Inventory.SyncedAt)
		got, err := s.Inventory(ctx, p.ID)
		require.NoError(t, err)
		require.Equal(t, p.Revision, got.Revision)
		require.Len(t, got.Inbounds, 6)
		require.Len(t, got.Nodes, 2)
		for i, item := range got.Inbounds {
			require.Equal(t, i < 2, item.Selectable)
		}
		require.Equal(t, 1, calls)

		failed, err := s.Sync(ctx, admin, p.ID, p.Revision)
		require.NoError(t, err)
		require.Equal(t, p.Snapshot, failed.Snapshot)
		require.Equal(t, contract.InventoryInvalid, failed.Inventory.Status)
		require.Equal(t, syncedAt, failed.Inventory.SyncedAt)
		require.Equal(t, 6, failed.Inventory.InboundCount)
		stale, err := s.Inventory(ctx, p.ID)
		require.NoError(t, err)
		got.Revision = failed.Revision
		for i := range got.Inbounds {
			got.Inbounds[i].Selectable = false
		}
		require.Equal(t, got, stale)
		var detail string
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT detail FROM audit_log WHERE action='panel.synced' AND subject=$1 AND detail<>'ready'", p.ID).Scan(&detail))
		require.Equal(t, "invalid", detail)
		data, err := json.Marshal([]any{failed, stale})
		require.NoError(t, err)
		for _, secret := range []string{*in.Token, "/ops", "private upstream error"} {
			require.NotContains(t, string(data), secret)
		}

		// An empty successful pair is authoritative.
		p, err = s.Sync(ctx, admin, p.ID, failed.Revision)
		require.NoError(t, err)
		require.Equal(t, contract.InventoryReady, p.Inventory.Status)
		require.Zero(t, p.Inventory.InboundCount)
		require.Zero(t, p.Inventory.NodeCount)
		got, err = s.Inventory(ctx, p.ID)
		require.NoError(t, err)
		empty.Revision = p.Revision
		require.Equal(t, empty, got)
		require.Equal(t, 3, calls)
	})
}

func TestPanelInventoryCredentialChange(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		calls := 0
		client := inventoryReader(func(context.Context, string, string) (xui.Inventory, error) {
			calls++
			return xui.Inventory{Nodes: []xui.Node{{ID: 1, Name: "A", Status: "online", Enabled: true}}}, nil
		})
		s, admin := serviceWithReader(t, pool, client)
		p, err := s.Save(ctx, admin, "", samplePanel())
		require.NoError(t, err)
		p, err = s.Sync(ctx, admin, p.ID, p.Revision)
		require.NoError(t, err)
		badKey := panels.New(pool, make([]byte, 32), client)
		p, err = badKey.Sync(ctx, admin, p.ID, p.Revision)
		require.NoError(t, err)
		require.Equal(t, contract.InventoryKeyError, p.Inventory.Status)
		require.Equal(t, 1, p.Inventory.NodeCount)
		require.Equal(t, 1, calls)
		for _, enabled := range []bool{true, false} {
			in := contract.PanelInput{Name: p.Name, Enabled: &enabled, Revision: &p.Revision, Reason: "调整配置"}
			if enabled {
				in.Token = new(rand.Text())
			}
			p, err = s.Save(ctx, admin, p.ID, in)
			require.NoError(t, err)
			require.Nil(t, p.Inventory)
			got, err := s.Inventory(ctx, p.ID)
			require.NoError(t, err)
			require.Empty(t, got.Nodes)
			next, err := s.Sync(ctx, admin, p.ID, p.Revision)
			if enabled {
				require.NoError(t, err)
				p = next
			} else {
				require.ErrorIs(t, err, panels.ErrDisabled)
			}
		}
		require.Equal(t, 2, calls)
	})
}

func TestLatePanelSyncCannotOverwriteEdit(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		started, release := make(chan struct{}), make(chan struct{})
		s, admin := serviceWithReader(t, pool, inventoryReader(func(ctx context.Context, _, _ string) (xui.Inventory, error) {
			close(started)
			select {
			case <-release:
				return xui.Inventory{Nodes: []xui.Node{{ID: 1, Name: "旧节点", Status: "online", Enabled: true}}}, nil
			case <-ctx.Done():
				return xui.Inventory{}, ctx.Err()
			}
		}))
		p, err := s.Save(ctx, admin, "", samplePanel())
		require.NoError(t, err)
		done := make(chan error, 1)
		go func() { _, err := s.Sync(ctx, admin, p.ID, p.Revision); done <- err }()
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("sync did not start")
		}
		_, err = s.Sync(ctx, admin, p.ID, p.Revision)
		require.ErrorIs(t, err, panels.ErrBusy)
		_, err = s.Check(ctx, admin, p.ID, p.Revision)
		require.ErrorIs(t, err, panels.ErrBusy)
		updated, err := s.Save(ctx, admin, p.ID, contract.PanelInput{Name: p.Name, Enabled: new(true), Revision: &p.Revision, Token: new(rand.Text()), Reason: "更新凭据"})
		require.NoError(t, err)
		close(release)
		require.ErrorIs(t, <-done, panels.ErrConflict)
		list, err := s.List(ctx)
		require.NoError(t, err)
		require.Equal(t, []contract.Panel{updated}, list)
		data, err := s.Inventory(ctx, p.ID)
		require.NoError(t, err)
		require.Empty(t, data.Nodes)
		var audits int
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM audit_log WHERE action='panel.synced'").Scan(&audits))
		require.Zero(t, audits)
	})
}
