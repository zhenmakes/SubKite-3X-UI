// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

// Package panels manages read-only monitoring connections, independently
// of the commerce delivery adapter. Only Check may contact a remote panel.
package panels

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/adapters/xui"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/store"
)

type Reader interface {
	Status(context.Context, string, string) (xui.Snapshot, error)
}

type Service struct {
	pool     *db.DB
	key      []byte
	client   Reader
	mu       sync.Mutex
	checking map[string]bool
}

func New(pool *db.DB, key []byte, client Reader) *Service {
	return &Service{pool: pool, key: key, client: client, checking: make(map[string]bool)}
}

var (
	ErrConflict  = errors.New("panel changed")
	ErrDuplicate = errors.New("duplicate panel name")
	ErrKey       = errors.New("panel key unavailable")
	ErrDisabled  = errors.New("panel disabled")
	ErrInUse     = errors.New("panel referenced by service lines")
	ErrBusy      = errors.New("panel check in progress")
)

type Invalid string

func (i Invalid) Error() string { return string(i) }

// Never serialize a database row. Only the fields below are visible to admins.
func view(row store.ManagedPanel) (contract.Panel, error) {
	out := contract.Panel{
		ID: row.ID, Name: row.Name, Origin: row.Origin, HasBasePath: row.HasBasePath,
		Enabled: row.Enabled, Revision: int(row.Revision), CheckStatus: contract.PanelCheckStatus(row.CheckStatus),
		CheckedAt: row.CheckedAt, LatencyMs: int(row.LatencyMs),
	}
	if row.Snapshot != "" {
		var snap contract.PanelSnapshot
		if err := json.Unmarshal([]byte(row.Snapshot), &snap); err != nil {
			return contract.Panel{}, err
		}
		out.Snapshot = &snap
	}
	return out, nil
}

func (s *Service) List(ctx context.Context) ([]contract.Panel, error) {
	rows, err := store.New(s.pool).Panels(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]contract.Panel, 0, len(rows))
	for _, row := range rows {
		p, err := view(row)
		if err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, nil
}

func audit(ctx context.Context, tx *sql.Tx, actor, id, action, reason string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO audit_log(actor_id,subject,action,detail) VALUES($1,$2,$3,$4)`, actor, id, "panel."+action, reason)
	return err
}

func (s *Service) Save(ctx context.Context, actor, id string, in contract.PanelInput) (contract.Panel, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 48 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return contract.Panel{}, Invalid("面板名称需要 1 至 48 个字符")
	}
	if in.Enabled == nil || in.Revision == nil || (id == "" && *in.Revision != 0) || (id != "" && *in.Revision < 1) {
		return contract.Panel{}, Invalid("请检查启用状态和修订号")
	}
	var saved store.ManagedPanel
	err := s.pool.InTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		var err error
		row := store.ManagedPanel{ID: uuid.NewString()}
		if id != "" {
			row, err = q.GetPanel(ctx, id)
			if err != nil {
				return err
			}
			if int(row.Revision) != *in.Revision {
				return ErrConflict
			}
		}
		if err = s.configure(&row, in); err != nil {
			return err
		}
		action := "created"
		if id == "" {
			saved, err = q.InsertPanel(ctx, store.InsertPanelParams{
				ID: row.ID, Name: name, Origin: row.Origin, HasBasePath: row.HasBasePath, Credentials: row.Credentials, Enabled: *in.Enabled,
			})
			if errors.Is(err, sql.ErrNoRows) {
				return ErrDuplicate
			}
		} else {
			action = "updated"
			if row.Enabled != *in.Enabled || value(in.Token) != "" {
				row.CheckStatus, row.CheckedAt, row.LatencyMs, row.Snapshot = "unchecked", "", 0, ""
			}
			saved, err = q.EditPanel(ctx, store.EditPanelParams{
				ID: id, Name: name, Origin: row.Origin, HasBasePath: row.HasBasePath, Credentials: row.Credentials,
				Enabled: *in.Enabled, Revision: row.Revision, CheckStatus: row.CheckStatus,
				CheckedAt: row.CheckedAt, LatencyMs: row.LatencyMs, Snapshot: row.Snapshot,
			})
			if errors.Is(err, sql.ErrNoRows) {
				return ErrConflict
			}
			if db.IsUniqueViolation(err) {
				return ErrDuplicate
			}
		}
		if err != nil {
			return err
		}
		return audit(ctx, tx, actor, saved.ID, action, in.Reason)
	})
	if err != nil {
		return contract.Panel{}, err
	}
	return view(saved)
}

func (s *Service) Remove(ctx context.Context, actor, id string, in contract.PanelRemoval) error {
	if in.Revision < 1 || in.Revision > 1<<31-1 {
		return Invalid("请检查修订号")
	}
	return s.pool.InTx(ctx, func(tx *sql.Tx) error {
		// Line assignment takes the same panel lock before writing the mapping.
		var revision int
		err := tx.QueryRowContext(ctx, s.pool.ForUpdate("SELECT revision FROM managed_panels WHERE id=$1"), id).Scan(&revision)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && revision != in.Revision) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		var inUse bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM service_lines WHERE panel_id=$1)", id).Scan(&inUse); err != nil {
			return err
		}
		if inUse {
			return ErrInUse
		}
		n, err := store.New(tx).RemovePanel(ctx, store.RemovePanelParams{ID: id, Revision: int32(in.Revision)})
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		return audit(ctx, tx, actor, id, "removed", in.Reason)
	})
}

// Bound outbound work without holding a database connection during DNS or TLS.
func (s *Service) Check(ctx context.Context, actor, id string, revision int) (contract.Panel, error) {
	if revision < 1 {
		return contract.Panel{}, Invalid("请检查修订号")
	}
	s.mu.Lock()
	if s.checking[id] || len(s.checking) >= 4 {
		s.mu.Unlock()
		return contract.Panel{}, ErrBusy
	}
	s.checking[id] = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.checking, id); s.mu.Unlock() }()

	row, err := store.New(s.pool).GetPanel(ctx, id)
	if err != nil {
		return contract.Panel{}, err
	}
	if int(row.Revision) != revision {
		return contract.Panel{}, ErrConflict
	}
	if !row.Enabled {
		return contract.Panel{}, ErrDisabled
	}
	start := time.Now()
	update := store.RecordPanelCheckParams{ID: id, Revision: row.Revision, CheckStatus: "key_error"}
	if c, err := s.open(row); err == nil {
		snap, err := s.client.Status(ctx, row.Origin+c.Path, c.Token)
		if err == nil {
			encoded, err := json.Marshal(contract.PanelSnapshot{
				PanelVersion: snap.PanelVersion, XrayVersion: snap.XrayVersion,
				XrayState:  contract.PanelSnapshotXrayState(snap.XrayState),
				CPUPercent: snap.CPUPercent, MemoryPercent: snap.MemoryPercent, UptimeSeconds: snap.UptimeSeconds,
			})
			if err != nil {
				return contract.Panel{}, err
			}
			update.CheckStatus, update.Snapshot = "online", string(encoded)
		} else {
			update.CheckStatus = xui.ErrorCode(err)
		}
	}
	update.CheckedAt = time.Now().UTC().Format(time.RFC3339)
	update.LatencyMs = int32(time.Since(start).Milliseconds())
	// An edit, removal, or disable during a probe invalidates its result.
	err = s.pool.InTx(ctx, func(tx *sql.Tx) error {
		var err error
		row, err = store.New(tx).RecordPanelCheck(ctx, update)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		return audit(ctx, tx, actor, id, "checked", row.CheckStatus)
	})
	if err != nil {
		return contract.Panel{}, err
	}
	return view(row)
}
