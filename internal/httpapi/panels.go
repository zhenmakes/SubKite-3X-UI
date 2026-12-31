// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"errors"
	"net/http"

	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/panels"
)

func panelResponse(w http.ResponseWriter, data any, err error) {
	var invalid panels.Invalid
	switch {
	case errors.As(err, &invalid):
		problem(w, 400, "invalid_panel", invalid.Error())
	case errors.Is(err, panels.ErrConflict):
		problem(w, 409, "panel_conflict", "记录已变更或已被移除，请刷新后重试")
	case errors.Is(err, panels.ErrDuplicate):
		problem(w, 409, "panel_name_taken", "面板名称已存在，请使用其他名称")
	case errors.Is(err, panels.ErrInUse):
		problem(w, 409, "panel_in_use", "面板仍关联线路或客户端，无法移除、停用或更换地址")
	case errors.Is(err, panels.ErrDisabled):
		problem(w, 409, "panel_disabled", "请先启用该面板")
	case errors.Is(err, panels.ErrKey):
		problem(w, 409, "panel_key_error", "无法读取原凭据，请检查应用密钥或同时重新填写地址与令牌")
	case errors.Is(err, panels.ErrBusy):
		problem(w, 429, "panel_busy", "正在测试连接或同步资源，请稍后刷新")
	default:
		respond(w, data, err)
	}
}

func (a *API) AdminPanels(w http.ResponseWriter, r *http.Request) {
	list, err := a.panels.List(r.Context())
	for i := range list {
		a.markDeliveryPanel(&list[i])
	}
	panelResponse(w, list, err)
}

func (a *API) markDeliveryPanel(p *contract.Panel) {
	if a.orders != nil && p.ID != "" && a.orders.DeliveryPanelID() == p.ID {
		p.AutoDelivery = new(true)
	}
}

func (a *API) CreatePanel(w http.ResponseWriter, r *http.Request) {
	a.savePanel(w, r, "")
}

func (a *API) UpdatePanel(w http.ResponseWriter, r *http.Request, id string) {
	a.savePanel(w, r, id)
}

func (a *API) savePanel(w http.ResponseWriter, r *http.Request, id string) {
	var body contract.PanelInput
	if !readJSON(w, r, &body) {
		return
	}
	if body.Reason = adminReason(w, body.Reason); body.Reason == "" {
		return
	}
	p, err := a.panels.Save(r.Context(), viewer(r).ID, id, body)
	a.markDeliveryPanel(&p)
	panelResponse(w, p, err)
}

func (a *API) CheckPanel(w http.ResponseWriter, r *http.Request, id string) {
	var body contract.PanelCheck
	if !readJSON(w, r, &body) {
		return
	}
	p, err := a.panels.Check(r.Context(), viewer(r).ID, id, body.Revision)
	a.markDeliveryPanel(&p)
	panelResponse(w, p, err)
}

func (a *API) RemovePanel(w http.ResponseWriter, r *http.Request, id string) {
	var body contract.PanelRemoval
	if !readJSON(w, r, &body) {
		return
	}
	if body.Reason = adminReason(w, body.Reason); body.Reason == "" {
		return
	}
	err := a.panels.Remove(r.Context(), viewer(r).ID, id, body)
	panelResponse(w, contract.Message{Message: "已移除本地面板记录"}, err)
}

func (a *API) GetPanelInventory(w http.ResponseWriter, r *http.Request, id string) {
	inventory, err := a.panels.Inventory(r.Context(), id)
	panelResponse(w, inventory, err)
}

func (a *API) SyncPanel(w http.ResponseWriter, r *http.Request, id string) {
	var body contract.PanelCheck
	if !readJSON(w, r, &body) {
		return
	}
	p, err := a.panels.Sync(r.Context(), viewer(r).ID, id, body.Revision)
	a.markDeliveryPanel(&p)
	panelResponse(w, p, err)
}
