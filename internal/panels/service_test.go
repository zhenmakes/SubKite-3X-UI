// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package panels_test

import (
	"context"
	"crypto/rand"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/adapters/xui"
	"subkite.local/subscriptions/internal/auth"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/panels"
	"subkite.local/subscriptions/internal/testdb"
)

type reader func(context.Context, string, string) (xui.Snapshot, error)

func (r reader) Status(ctx context.Context, base, key string) (xui.Snapshot, error) {
	return r(ctx, base, key)
}

func (reader) Inventory(context.Context, string, string) (xui.Inventory, error) {
	panic("unexpected inventory request")
}

func panelService(t *testing.T, pool *db.DB, client reader) (*panels.Service, string) {
	t.Helper()
	return serviceWithReader(t, pool, client)
}

func serviceWithReader(t *testing.T, pool *db.DB, client panels.Reader) (*panels.Service, string) {
	t.Helper()
	ctx := t.Context()
	require.NoError(t, auth.New(pool, false).EnsureAdmin(ctx, "admin@example.test", rand.Text()))
	var id string
	require.NoError(t, pool.QueryRowContext(ctx, "SELECT id FROM users WHERE role='admin'").Scan(&id))
	key, err := pool.AppSecret(ctx)
	require.NoError(t, err)
	return panels.New(pool, key, client), id
}

func samplePanel() contract.PanelInput {
	return contract.PanelInput{Name: "Sample", BaseURL: new("https://example.test/ops/"), Token: new(rand.Text()), Enabled: new(true), Revision: new(0), Reason: "配置测试"}
}

func TestCheckAndRotate(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		in := samplePanel()
		token := *in.Token
		calls := 0
		s, admin := panelService(t, pool, func(_ context.Context, base, key string) (xui.Snapshot, error) {
			calls++
			require.True(t, base == "https://example.test/ops" && key == token)
			if calls == 2 {
				return xui.Snapshot{}, errors.New("private remote message")
			}
			return xui.Snapshot{PanelVersion: "3.13.0", XrayState: "running", CPUPercent: 2.25, MemoryPercent: 55, UptimeSeconds: 60}, nil
		})
		p, err := s.Save(ctx, admin, "", in)
		require.NoError(t, err)
		require.Zero(t, calls)
		p, err = s.Check(ctx, admin, p.ID, p.Revision)
		require.NoError(t, err)
		require.Equal(t, contract.PanelOnline, p.CheckStatus)
		require.NotEmpty(t, p.CheckedAt)
		require.NotNil(t, p.Snapshot)
		require.Equal(t, 2.25, p.Snapshot.CPUPercent)
		require.Equal(t, contract.XrayRunning, p.Snapshot.XrayState)
		list, err := s.List(ctx)
		require.NoError(t, err)
		require.Equal(t, []contract.Panel{p}, list)
		p, err = s.Check(ctx, admin, p.ID, p.Revision)
		require.NoError(t, err)
		require.Equal(t, contract.PanelInvalid, p.CheckStatus)
		require.Nil(t, p.Snapshot)
		token = rand.Text()
		in.Revision, in.BaseURL, in.Token = &p.Revision, nil, &token
		p, err = s.Save(ctx, admin, p.ID, in)
		require.NoError(t, err)
		require.Empty(t, p.CheckedAt)
		p, err = s.Check(ctx, admin, p.ID, p.Revision)
		require.NoError(t, err)
		require.Equal(t, contract.PanelOnline, p.CheckStatus)
		require.Equal(t, 3, calls)
	})
}

func TestLateCheckCannotUndoDisable(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		started, release := make(chan struct{}), make(chan struct{})
		s, admin := panelService(t, pool, func(ctx context.Context, _, _ string) (xui.Snapshot, error) {
			close(started)
			select {
			case <-release:
				return xui.Snapshot{PanelVersion: "3.13.0", XrayState: "running"}, nil
			case <-ctx.Done():
				return xui.Snapshot{}, ctx.Err()
			}
		})
		p, err := s.Save(ctx, admin, "", samplePanel())
		require.NoError(t, err)
		done := make(chan error, 1)
		go func() { _, err := s.Check(ctx, admin, p.ID, p.Revision); done <- err }()
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("check did not start")
		}
		_, err = s.Check(ctx, admin, p.ID, p.Revision)
		require.ErrorIs(t, err, panels.ErrBusy)
		disabled, err := s.Save(ctx, admin, p.ID, contract.PanelInput{
			Name: p.Name, Enabled: new(false), Reason: "停用主控", Revision: &p.Revision,
		})
		require.NoError(t, err)
		close(release)
		require.ErrorIs(t, <-done, panels.ErrConflict)
		got, err := s.List(ctx)
		require.NoError(t, err)
		require.Equal(t, []contract.Panel{disabled}, got)
	})
}
