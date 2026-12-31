// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"database/sql"
	"errors"

	"subkite.local/subscriptions/internal/lines"
	"subkite.local/subscriptions/internal/store"
)

// AutoLineOption is only a catalog hint. Writes recheck the inventory while
// holding the panel lock. No network calls occur in the order transaction.
func (s *Service) AutoLineOption(ctx context.Context) func(string, int) bool {
	id := s.DeliveryPanelID()
	var available selection
	if id != "" {
		available, _ = s.selection(ctx, s.pool)
	}
	return func(panel string, inbound int) bool {
		_, ok := available[inbound]
		return id != "" && panel == id && ok
	}
}

func (s *Service) autoSelection(ctx context.Context, tx *sql.Tx) (selection, error) {
	id := s.DeliveryPanelID()
	if id == "" {
		return nil, ErrDisabled
	}
	var active string
	err := tx.QueryRowContext(ctx, s.pool.ForShare("SELECT id FROM managed_panels WHERE id=$1 AND enabled"), id).Scan(&active)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDisabled
	}
	if err != nil {
		return nil, err
	}
	return s.selection(ctx, tx)
}

func (s *Service) ValidateAutoPlan(ctx context.Context, tx *sql.Tx, codes []string) error {
	if len(codes) == 0 || len(codes) > lines.Max {
		return ErrDisabled
	}
	available, err := s.autoSelection(ctx, tx)
	if err != nil {
		return err
	}
	seen := make(map[int]bool, len(codes))
	for _, code := range codes {
		var inbound int
		err = tx.QueryRowContext(ctx, "SELECT inbound_id FROM service_lines WHERE code=$1 AND enabled AND panel_id=$2 AND inbound_id IS NOT NULL", code, s.DeliveryPanelID()).Scan(&inbound)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDisabled
		}
		if err != nil {
			return err
		}
		if _, ok := available[inbound]; !ok || seen[inbound] {
			return ErrDisabled
		}
		seen[inbound] = true
	}
	return nil
}

// Freeze node and port alongside the inbound ID on a new sale. Renewals,
// top-ups, checkout and gifts must never follow a moved or repurposed inbound.
func (s *Service) resolveAuto(ctx context.Context, tx *sql.Tx, items []lines.Item, purchase bool) ([]endpoint, error) {
	available, err := s.autoSelection(ctx, tx)
	if err != nil {
		return nil, err
	}
	selected, err := s.selectLines(items, available)
	if err != nil {
		return nil, err
	}
	for i, t := range selected {
		if purchase {
			items[i].NodeID, items[i].Port = t.Node, t.Port
		} else if items[i].NodeID != t.Node || items[i].Port != t.Port {
			return nil, ErrUnavailable
		}
	}
	return selected, nil
}

func (s *Service) autoTargets(ctx context.Context, tx *sql.Tx, o store.Order) ([]endpoint, error) {
	if !o.AutoDelivery || !o.XuiDelivery || o.AutoPanelID == "" || s.DeliveryPanelID() != o.AutoPanelID {
		return nil, ErrDisabled
	}
	items, err := lines.Decode(o.LineSnapshot)
	if err != nil {
		return nil, ErrUnavailable
	}
	return s.resolveAuto(ctx, tx, items, false)
}

// A signed receipt can arrive after the panel went offline. Account against
// the original order, then let the worker recheck authorization and inventory
// before any remote write. A missing panel must never cause local fulfillment.
func (s *Service) paidTargets(ctx context.Context, tx *sql.Tx, o store.Order) ([]endpoint, error) {
	if !o.XuiDelivery || o.AutoPanelID == "" {
		return nil, ErrDisabled
	}
	var id string
	err := tx.QueryRowContext(ctx, s.pool.ForShare("SELECT id FROM managed_panels WHERE id=$1"), o.AutoPanelID).Scan(&id)
	if err != nil {
		return nil, err
	}
	items, err := lines.Decode(o.LineSnapshot)
	if err != nil {
		return nil, ErrUnavailable
	}
	endpoints := make([]endpoint, len(items))
	for i, item := range items {
		if item.PanelID != id || item.Port < 1 || item.Port > 65535 || item.NodeID < 0 {
			return nil, ErrUnavailable
		}
		endpoints[i] = endpoint{item.InboundID, item.NodeID, item.Port}
	}
	return endpoints, nil
}
