// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/lines"
	"subkite.local/subscriptions/internal/panels"
)

var (
	errLineInUse       = errors.New("line in use")
	errPanelMissing    = errors.New("panel missing")
	errLineUnavailable = errors.New("unavailable plan selection")
)

const lineQuery = `SELECT l.code,l.name,l.enabled,COALESCE(l.panel_id,''),COALESCE(l.inbound_id,0),
 l.revision,COALESCE(m.name,''),
 (SELECT COUNT(*) FROM plan_lines WHERE line_code=l.code),
 (SELECT COUNT(*) FROM plan_lines pl JOIN plans p ON p.id=pl.plan_id WHERE pl.line_code=l.code AND p.active)
 FROM service_lines l LEFT JOIN managed_panels m ON m.id=l.panel_id`

func scanLine(row interface{ Scan(...any) error }) (contract.AdminLine, error) {
	var l contract.AdminLine
	err := row.Scan(&l.Code, &l.Name, &l.Enabled, &l.PanelID, &l.InboundID, &l.Revision, &l.PanelName, &l.PlanCount, &l.ActivePlanCount)
	return l, err
}

func (a *API) AdminLines(w http.ResponseWriter, r *http.Request) {
	available := a.autoLines(r.Context())
	adminList(w, r, a.pool.DB, lineQuery+" ORDER BY l.code", func(rows *sql.Rows) (contract.AdminLine, error) {
		line, err := scanLine(rows)
		if line.Enabled && available(line.PanelID, line.InboundID) {
			line.AutoDelivery = new(true)
		}
		return line, err
	})
}

func (a *API) autoLines(ctx context.Context) func(string, int) bool {
	if a.orders == nil {
		return func(string, int) bool { return false }
	}
	return a.orders.AutoLineOption(ctx)
}

// All writes to the catalog take this singleton lock before checking cross-table
// constraints. Purchases only need a shared lock on their selected plan.
func (a *API) lockCatalog(ctx context.Context, tx *sql.Tx) error {
	var id int
	return tx.QueryRowContext(ctx, a.pool.ForUpdate("SELECT id FROM site_settings WHERE id=1")).Scan(&id)
}

func lineResponse(w http.ResponseWriter, data any, err error) {
	switch {
	case errors.Is(err, commerce.ErrConflict), errors.Is(err, sql.ErrNoRows):
		problem(w, 409, "line_conflict", "线路已变更或移除，请刷新后重试")
	case errors.Is(err, panels.ErrConflict):
		problem(w, 409, "line_conflict", "主控资源已变更，请重新载入并选择入站")
	case errors.Is(err, panels.ErrDisabled), errors.Is(err, panels.ErrInbound):
		problem(w, 409, "invalid_binding", "入站不可用，请检查主控、节点和入站的启用状态并重新同步")
	case errors.Is(err, errPanelMissing):
		problem(w, 409, "panel_missing", "关联面板已移除，请重新选择")
	case errors.Is(err, errLineInUse):
		problem(w, 409, "line_in_use", "在售套餐的线路不能停用。移除线路前，请先解除所有套餐关联")
	case errors.Is(err, errAutoPlanUnavailable):
		problem(w, 409, "auto_delivery_unavailable", "在售自动交付套餐的线路须绑定指定主控的可用 VLESS 入站，请先下架相关套餐或重新选择")
	case db.IsUniqueViolation(err):
		problem(w, 409, "line_duplicate", "线路代码、名称或面板入站已被占用")
	default:
		respond(w, data, err)
	}
}

func (a *API) CreateLine(w http.ResponseWriter, r *http.Request) {
	a.saveLine(w, r, "")
}

func (a *API) UpdateLine(w http.ResponseWriter, r *http.Request, code string) {
	a.saveLine(w, r, code)
}

func (a *API) saveLine(w http.ResponseWriter, r *http.Request, code string) {
	var body contract.LineInput
	if !readJSON(w, r, &body) {
		return
	}
	why := adminReason(w, body.Reason)
	if why == "" {
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if !lines.ValidCode(body.Code) || !lines.ValidName(body.Name) || body.Enabled == nil ||
		body.Revision == nil || *body.Revision < 0 || *body.Revision > 1<<31-1 ||
		(code == "") != (*body.Revision == 0) || (code != "" && body.Code != code) {
		problem(w, 400, "invalid_line", "请检查线路代码、名称、启用状态和修订号")
		return
	}
	if body.PanelID == nil || body.InboundID == nil || !lines.ValidBinding(*body.PanelID, *body.InboundID) ||
		(body.PanelRevision != nil && (*body.PanelID == "" || *body.PanelRevision < 1 || *body.PanelRevision > 1<<31-1)) {
		problem(w, 400, "invalid_binding", "请选择面板并填写有效入站编号，或同时清空映射")
		return
	}
	ctx := r.Context()
	var saved contract.AdminLine
	err := a.pool.InTx(ctx, func(tx *sql.Tx) error {
		if err := a.lockCatalog(ctx, tx); err != nil {
			return err
		}
		var prev contract.AdminLine
		var err error
		if code != "" {
			prev, err = scanLine(tx.QueryRowContext(ctx, lineQuery+" WHERE l.code=$1", code))
			if err != nil {
				return err
			}
			if prev.Revision != *body.Revision {
				return commerce.ErrConflict
			}
			if !*body.Enabled && prev.ActivePlanCount != 0 {
				return errLineInUse
			}
			if prev.Name == body.Name && prev.Enabled == *body.Enabled && prev.PanelID == *body.PanelID && prev.InboundID == *body.InboundID {
				saved = prev
				return nil
			}
		}
		rebound := prev.PanelID != *body.PanelID || prev.InboundID != *body.InboundID
		if *body.PanelID != "" && rebound {
			var id string
			err := tx.QueryRowContext(ctx, a.pool.ForUpdate("SELECT id FROM managed_panels WHERE id=$1"), *body.PanelID).Scan(&id)
			if errors.Is(err, sql.ErrNoRows) {
				return errPanelMissing
			}
			if err != nil {
				return err
			}
			if err := panels.ValidateBinding(ctx, tx, id, *body.InboundID, body.PanelRevision); err != nil {
				return err
			}
		}
		action := "line.created"
		if code == "" {
			_, err = tx.ExecContext(ctx, `INSERT INTO service_lines(code,name,enabled,panel_id,inbound_id)
       VALUES ($1,$2,$3,NULLIF($4,''),NULLIF($5,0))`, body.Code, body.Name, *body.Enabled, *body.PanelID, *body.InboundID)
		} else {
			action = "line.updated"
			_, err = tx.ExecContext(ctx, `UPDATE service_lines SET name=$2, enabled=$3, panel_id=NULLIF($4,''),inbound_id=NULLIF($5,0),
      revision=revision+1 WHERE code=$1`, code, body.Name, *body.Enabled, *body.PanelID, *body.InboundID)
			if err == nil {
				_, err = tx.ExecContext(ctx, `UPDATE plans SET revision=revision+1 WHERE id IN
         (SELECT plan_id FROM plan_lines WHERE line_code=$1)`, code)
			}
		}
		if err != nil {
			return err
		}
		// A line edit also changes the selection of its active plans.
		if rebound && prev.ActivePlanCount > 0 {
			var automatic bool
			err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM plan_lines pl JOIN plans p ON p.id=pl.plan_id
				WHERE pl.line_code=$1 AND p.active AND p.auto_delivery)`, code).Scan(&automatic)
			if err != nil {
				return err
			}
			if automatic {
				if err := a.validateAutoPlan(ctx, tx, []string{code}); err != nil {
					return err
				}
			}
		}
		saved, err = scanLine(tx.QueryRowContext(ctx, lineQuery+" WHERE l.code=$1", body.Code))
		if err != nil {
			return err
		}
		return adminLog(r, tx, body.Code, action, why+" · "+body.Name)
	})
	if err == nil && saved.Enabled && a.autoLines(ctx)(saved.PanelID, saved.InboundID) {
		saved.AutoDelivery = new(true)
	}
	lineResponse(w, saved, err)
}

func (a *API) RemoveLine(w http.ResponseWriter, r *http.Request, code string) {
	var body contract.LineRemoval
	if !readJSON(w, r, &body) {
		return
	}
	why := adminReason(w, body.Reason)
	if why == "" {
		return
	}
	if !lines.ValidCode(code) || body.Revision < 1 || body.Revision > 1<<31-1 {
		fail(w, commerce.ErrInvalid)
		return
	}
	ctx := r.Context()
	err := a.pool.InTx(ctx, func(tx *sql.Tx) error {
		if err := a.lockCatalog(ctx, tx); err != nil {
			return err
		}
		prev, err := scanLine(tx.QueryRowContext(ctx, lineQuery+" WHERE l.code=$1", code))
		if err != nil {
			return err
		}
		if prev.Revision != body.Revision {
			return commerce.ErrConflict
		}
		if prev.PlanCount != 0 {
			return errLineInUse
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM service_lines WHERE code=$1", code); err != nil {
			return err
		}
		return adminLog(r, tx, code, "line.removed", why+" · "+prev.Name)
	})
	lineResponse(w, contract.Message{Message: "已移除线路"}, err)
}
