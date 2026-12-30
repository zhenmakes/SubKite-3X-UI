// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package panels

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"subkite.local/subscriptions/internal/adapters/xui"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/store"
)

// Only persist the safe display fields, never a panel API response. Recompute
// selectability on read so a failed sync cannot leave stale resources usable.
type resources struct {
	Nodes    []contract.PanelNode    `json:"nodes"`
	Inbounds []contract.PanelInbound `json:"inbounds"`
}

func project(inv xui.Inventory) resources {
	out := resources{Nodes: make([]contract.PanelNode, 0, len(inv.Nodes)), Inbounds: make([]contract.PanelInbound, 0, len(inv.Inbounds))}
	for _, n := range inv.Nodes {
		out.Nodes = append(out.Nodes, contract.PanelNode{ID: n.ID, Name: n.Name, Enabled: n.Enabled, Status: contract.PanelNodeStatus(n.Status)})
	}
	for _, i := range inv.Inbounds {
		out.Inbounds = append(out.Inbounds, contract.PanelInbound{ID: i.ID, NodeID: i.NodeID, Remark: i.Remark, Protocol: i.Protocol, Port: i.Port, Enabled: i.Enabled})
	}
	return out
}

// Sync fetches both lists before the transaction. A concurrent edit wins over
// the remote result. A failure records only its code and retains the last pair.
func (s *Service) Sync(ctx context.Context, actor, id string, revision int) (contract.Panel, error) {
	row, err := s.beginRead(ctx, id, revision)
	if err != nil {
		return contract.Panel{}, err
	}
	defer s.endRead(id)

	var summary contract.PanelInventorySummary
	if row.InventorySummary != "" {
		if err = json.Unmarshal([]byte(row.InventorySummary), &summary); err != nil {
			return contract.Panel{}, err
		}
	}
	summary.AttemptedAt = time.Now().UTC().Format(time.RFC3339)
	summary.Status = contract.InventoryKeyError
	var snapshot []byte
	if c, keyErr := s.open(row); keyErr == nil {
		inv, readErr := s.client.Inventory(ctx, row.Origin+c.Path, c.Token)
		if readErr != nil {
			summary.Status = contract.PanelInventorySummaryStatus(xui.ErrorCode(readErr))
		} else {
			snapshot, err = json.Marshal(project(inv))
			if err != nil {
				return contract.Panel{}, err
			}
			summary.Status = contract.InventoryReady
			summary.SyncedAt = time.Now().UTC().Format(time.RFC3339)
			summary.NodeCount = len(inv.Nodes)
			summary.InboundCount = len(inv.Inbounds)
		}
	}
	encoded, err := json.Marshal(summary)
	if err != nil {
		return contract.Panel{}, err
	}
	err = s.pool.InTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		saved, err := q.RecordPanelSync(ctx, store.RecordPanelSyncParams{ID: id, Revision: row.Revision, InventorySummary: string(encoded)})
		if errors.Is(err, sql.ErrNoRows) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		if snapshot != nil {
			if err = q.PutPanelResources(ctx, store.PutPanelResourcesParams{PanelID: id, Resources: string(snapshot)}); err != nil {
				return err
			}
		}
		row = saved
		return audit(ctx, tx, actor, id, "synced", string(summary.Status))
	})
	if err != nil {
		return contract.Panel{}, err
	}
	return view(row)
}

func inventory(id string, row store.GetPanelResourcesRow) (contract.PanelInventory, error) {
	out := contract.PanelInventory{PanelID: id, Revision: int(row.Revision), Nodes: []contract.PanelNode{}, Inbounds: []contract.PanelInbound{}}
	if !row.Resources.Valid {
		return out, nil
	}
	var summary contract.PanelInventorySummary
	if err := json.Unmarshal([]byte(row.InventorySummary), &summary); err != nil {
		return out, err
	}
	var data resources
	if err := json.Unmarshal([]byte(row.Resources.String), &data); err != nil {
		return out, err
	}
	out.Nodes, out.Inbounds = data.Nodes, data.Inbounds
	enabled := map[int]bool{0: true} // local inbounds belong to the panel itself
	for _, node := range out.Nodes {
		if node.ID > 0 {
			enabled[node.ID] = node.Enabled
		}
	}
	for i, item := range out.Inbounds {
		out.Inbounds[i].Selectable = row.Enabled && summary.Status == contract.InventoryReady && item.Enabled && enabled[item.NodeID]
	}
	return out, nil
}

func (s *Service) Inventory(ctx context.Context, id string) (contract.PanelInventory, error) {
	row, err := store.New(s.pool).GetPanelResources(ctx, id)
	if err != nil {
		return contract.PanelInventory{}, err
	}
	return inventory(id, row)
}

var ErrInbound = errors.New("inbound not available")

// ValidateBinding runs inside the catalog write transaction, with the panel
// row already locked. Existing bindings are unaffected by inventory changes.
func ValidateBinding(ctx context.Context, tx *sql.Tx, id string, inbound int, revision *int) error {
	row, err := store.New(tx).GetPanelResources(ctx, id)
	if err != nil {
		return err
	}
	if !row.Enabled {
		return ErrDisabled
	}
	if revision != nil && *revision != int(row.Revision) {
		return ErrConflict
	}
	if row.InventorySummary == "" {
		// Compatibility with unsynced manual mappings. An old selection from a
		// cleared inventory must never silently become a manual mapping.
		if revision != nil {
			return ErrConflict
		}
		return nil
	}
	if revision == nil {
		return ErrConflict
	}
	snapshot, err := inventory(id, row)
	if err != nil {
		return err
	}
	for _, item := range snapshot.Inbounds {
		if item.ID == inbound && item.Selectable {
			return nil
		}
	}
	return ErrInbound
}
