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
	"slices"
	"strings"

	"github.com/google/uuid"

	"subkite.local/subscriptions/internal/adapters/xui"
	"subkite.local/subscriptions/internal/lines"
	"subkite.local/subscriptions/internal/panels"
	"subkite.local/subscriptions/internal/secretbox"
	"subkite.local/subscriptions/internal/store"
)

// XUIClient exchanges a single identity shared by all inbounds on a panel.
// A job contains an order ID, never panel or subscriber credentials.
type XUIClient interface {
	InspectClient(context.Context, string, string, xui.ClientTarget) (xui.ClientState, error)
	EnsureClient(context.Context, string, string, xui.ClientTarget) (xui.ClientState, error)
	ClientLinks(context.Context, string, string, xui.ClientTarget) ([]string, error)
}

type testDelivery struct {
	id          string
	client      XUIClient
	connections *panels.Service
}

// EnableXUITest pins this process to one explicitly configured test panel.
// Called only during startup. It never promotes a paid or queued demo order.
func (s *Service) EnableXUITest(id string, client XUIClient) {
	if id == "" || client == nil {
		s.test = nil
		return
	}
	s.test = &testDelivery{id, client, panels.New(s.pool, s.key, nil)}
}

type endpoint struct {
	Inbound, Node, Port int
}
type selection map[int]endpoint

func (s *Service) selection(ctx context.Context, q store.DBTX) (selection, error) {
	if s.test == nil {
		return nil, ErrDisabled
	}
	inv, err := panels.TestResources(ctx, q, s.test.id)
	if err != nil {
		return nil, ErrUnavailable
	}
	result := make(selection)
	for _, in := range inv.Inbounds {
		if in.Selectable && in.Protocol == "vless" {
			result[in.ID] = endpoint{in.ID, in.NodeID, in.Port}
		}
	}
	return result, nil
}

func (s *Service) samePanel(snapshot string) bool {
	if s.test == nil {
		return false
	}
	items, err := lines.Decode(snapshot)
	if err != nil {
		return false
	}
	for _, line := range items {
		if line.PanelID != s.test.id {
			return false
		}
	}
	return len(items) > 0
}

func (s *Service) selectLines(items []lines.Item, available selection) ([]endpoint, error) {
	var out []endpoint
	for _, item := range items {
		in, ok := available[item.InboundID]
		if !ok || item.PanelID != s.test.id {
			return nil, ErrDisabled
		}
		out = append(out, in)
	}
	if len(out) == 0 {
		return nil, ErrDisabled
	}
	return out, nil
}

// TestPanelOption is a hint for the staff list. Approval validates current
// resources and records the choice again under database locks.
func (s *Service) TestPanelOption(ctx context.Context) func(store.Order) string {
	if s.test == nil {
		return nil
	}
	available, err := s.selection(ctx, s.pool)
	if err != nil || len(available) == 0 {
		return nil
	}
	var name string
	if s.pool.QueryRowContext(ctx, "SELECT name FROM managed_panels WHERE id=$1 AND enabled", s.test.id).Scan(&name) != nil {
		return nil
	}
	return func(o store.Order) string {
		if o.Kind != "purchase" && !o.XuiDelivery {
			return ""
		}
		items, err := lines.Decode(o.LineSnapshot)
		if err != nil {
			return ""
		}
		if _, err = s.selectLines(items, available); err != nil {
			return ""
		}
		return name
	}
}

func (s *Service) approve(ctx context.Context, tx *sql.Tx, o store.Order, actor, reason string) ([]endpoint, error) {
	if s.test == nil {
		return nil, ErrDisabled
	}
	var id string
	if err := tx.QueryRowContext(ctx, s.pool.ForShare("SELECT id FROM managed_panels WHERE id=$1 AND enabled"), s.test.id).Scan(&id); err != nil {
		return nil, ErrDisabled
	}
	avail, err := s.selection(ctx, tx)
	if err != nil {
		return nil, err
	}
	items, err := lines.Decode(o.LineSnapshot)
	if err != nil {
		return nil, ErrUnavailable
	}
	selected, err := s.selectLines(items, avail)
	if err != nil {
		return nil, err
	}
	return selected, audit(ctx, tx, actor, o.ID, "order.xui_approved", reason)
}

// Generate once in the grant transaction. Replays must reuse this exact
// UUID and sub ID even if the worker lost the result of an earlier write.
type identity struct {
	UUID, SubID string
	Targets     []endpoint
}

func (s *Service) bindingAAD(id string) []byte { return []byte(s.test.id + "\x00" + id) }

func (s *Service) bindTargets(ctx context.Context, tx *sql.Tx, sub store.Subscription, selected []endpoint) error {
	if !sub.XuiDelivery {
		return ErrConflict
	}
	if sub.Version > 1 {
		prev, err := s.identity(ctx, tx, sub.ID)
		if err != nil {
			return err
		}
		if !slices.Equal(selected, prev.Targets) {
			return ErrConflict
		}
		return nil
	}
	var random [8]byte
	rand.Read(random[:])
	raw, err := json.Marshal(identity{uuid.NewString(), hex.EncodeToString(random[:]), selected})
	if err != nil {
		return err
	}
	defer clear(raw)
	box, err := secretbox.New(s.key, "xui-subscriber")
	if err != nil {
		return ErrUnavailable
	}
	sealed := box.Seal(nil, nil, raw, s.bindingAAD(sub.ID))
	_, err = tx.ExecContext(ctx, "INSERT INTO xui_clients(subscription_id,panel_id,identity_box) VALUES($1,$2,$3)", sub.ID, s.test.id, sealed)
	return err
}

func (s *Service) identity(ctx context.Context, q store.DBTX, id string) (identity, error) {
	var out identity
	if s.test == nil {
		return out, ErrDisabled
	}
	var data []byte
	if err := q.QueryRowContext(ctx, "SELECT identity_box FROM xui_clients WHERE subscription_id=$1 AND panel_id=$2", id, s.test.id).Scan(&data); err != nil {
		return out, ErrUnavailable
	}
	box, err := secretbox.New(s.key, "xui-subscriber")
	if err != nil {
		return out, ErrUnavailable
	}
	raw, err := box.Open(nil, nil, data, s.bindingAAD(id))
	if err != nil {
		return out, ErrUnavailable
	}
	defer clear(raw)
	if json.Unmarshal(raw, &out) != nil {
		return identity{}, ErrUnavailable
	}
	return out, nil
}

func (s *Service) target(ctx context.Context, sub store.Subscription, items []lines.Item) (xui.ClientTarget, []endpoint, error) {
	var t xui.ClientTarget
	if !sub.XuiDelivery || s.test == nil {
		return t, nil, ErrDisabled
	}
	who, err := s.identity(ctx, s.pool, sub.ID)
	if err != nil || len(items) != len(who.Targets) || len(items) == 0 {
		return t, nil, ErrUnavailable
	}
	t.Email = "sk-" + strings.ReplaceAll(sub.ID, "-", "")
	t.UUID, t.SubID, t.Quota = who.UUID, who.SubID, sub.QuotaBytes
	t.ExistingOnly = sub.ExpiresAt.Valid || sub.Version > 1
	if sub.ExpiresAt.Valid {
		t.ExpiryMS = sub.ExpiresAt.Time.UnixMilli()
	}
	for i, item := range items {
		if item.PanelID != s.test.id || item.InboundID != who.Targets[i].Inbound {
			return xui.ClientTarget{}, nil, ErrUnavailable
		}
		t.InboundIDs = append(t.InboundIDs, item.InboundID)
	}
	return t, who.Targets, nil
}
