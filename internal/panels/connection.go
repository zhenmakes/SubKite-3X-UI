// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package panels

import (
	"context"
	"database/sql"

	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/store"
)

// Resolve the local snapshot under the caller's transaction when approving an
// order. Do not issue a panel request while holding these locks.
func TestResources(ctx context.Context, db store.DBTX, id string) (contract.PanelInventory, error) {
	row, err := store.New(db).GetPanelResources(ctx, id)
	if err != nil {
		return contract.PanelInventory{}, err
	}
	return inventory(id, row)
}

// WithConnection keeps decrypted panel credentials out of jobs and snapshots.
func (s *Service) WithConnection(ctx context.Context, id string, fn func(base, token string) error) error {
	row, err := store.New(s.pool).GetPanel(ctx, id)
	if err != nil {
		return err
	}
	if !row.Enabled {
		return ErrDisabled
	}
	c, err := s.open(row)
	if err != nil {
		return err
	}
	return fn(row.Origin+c.Path, c.Token)
}

func (s *Service) protectEndpoint(ctx context.Context, tx *sql.Tx, before, after store.ManagedPanel, enabled bool) error {
	var used bool
	// Approval and endpoint mutation must take the same panel lock before
	// inspecting bindings. An ordinary credential rotation is still allowed.
	var rev int32
	if err := tx.QueryRowContext(ctx, s.pool.ForUpdate("SELECT revision FROM managed_panels WHERE id=$1"), before.ID).Scan(&rev); err != nil {
		return err
	}
	if rev != before.Revision {
		return ErrConflict
	}
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM xui_clients WHERE panel_id=$1)
 OR EXISTS(SELECT 1 FROM orders WHERE auto_delivery AND auto_panel_id=$1 AND status='pending' AND pay_before>CURRENT_TIMESTAMP)`, before.ID).Scan(&used); err != nil {
		return err
	}
	if !used {
		return nil
	}
	if !enabled || before.Origin != after.Origin {
		return ErrInUse
	}
	old, err := s.open(before)
	if err != nil {
		return err
	}
	next, err := s.open(after)
	if err != nil {
		return err
	}
	if old.Path != next.Path {
		return ErrInUse
	}
	return nil
}
