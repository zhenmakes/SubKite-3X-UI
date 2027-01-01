// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
)

func afterSalesView(data commerce.AfterSales, admin bool) contract.AfterSales {
	out := contract.AfterSales{
		CanRequestRefund: data.CanRequestRefund,
		CanCompensate:    admin && data.CanCompensate,
		Compensations:    make([]contract.CompensationInfo, 0, len(data.Compensations)),
	}
	if f := data.Refund; f != nil {
		out.Refund = &contract.RefundInfo{
			State: contract.RefundInfoState(f.State), Access: contract.RefundInfoAccess(f.Access),
			AmountMinor: decimal(f.AmountMinor), Currency: f.Currency, Revision: f.Revision,
			CreatedAt: date(f.CreatedAt), UpdatedAt: date(f.UpdatedAt),
		}
		if admin && f.Reason != "" {
			out.Refund.Reason = &f.Reason
		}
		if admin && out.Refund.State == contract.RefundRequested && f.ApprovalBlock != "" {
			block := contract.RefundInfoApprovalBlock(f.ApprovalBlock)
			out.Refund.ApprovalBlock = &block
		}
	}
	for _, item := range data.Compensations {
		c := contract.CompensationInfo{
			State: contract.CompensationInfoState(item.State), Days: item.Days,
			QuotaBytes: decimal(item.QuotaBytes), CreatedAt: date(item.CreatedAt),
		}
		if admin && item.Reason != "" {
			c.Reason = &item.Reason
		}
		out.Compensations = append(out.Compensations, c)
	}
	return out
}

func (a *API) GetOrderAfterSales(w http.ResponseWriter, r *http.Request, id contract.ResourceID) {
	a.afterSales(w, r, id, false)
}

func (a *API) AdminOrderAfterSales(w http.ResponseWriter, r *http.Request, id contract.ResourceID) {
	a.afterSales(w, r, id, true)
}

func (a *API) checkAfterSalesOrder(w http.ResponseWriter, id string) bool {
	if len(id) > 128 || !utf8.ValidString(id) || strings.ContainsRune(id, 0) {
		fail(w, sql.ErrNoRows)
		return false
	}
	if a.orders == nil {
		fail(w, commerce.ErrDisabled)
		return false
	}
	return true
}

func (a *API) afterSales(w http.ResponseWriter, r *http.Request, id string, admin bool) {
	if !a.checkAfterSalesOrder(w, id) {
		return
	}
	data, err := a.orders.AfterSales(r.Context(), viewer(r).ID, id, admin)
	respond(w, afterSalesView(data, admin), err)
}

func (a *API) RequestOrderRefund(w http.ResponseWriter, r *http.Request, id contract.ResourceID) {
	a.changeRefund(w, r, id, false)
}

func (a *API) ManageOrderRefund(w http.ResponseWriter, r *http.Request, id contract.ResourceID) {
	a.changeRefund(w, r, id, true)
}

func (a *API) changeRefund(w http.ResponseWriter, r *http.Request, id string, admin bool) {
	// Reject duplicate keys, nulls and omitted confirmations even when the
	// zero value (revision zero or confirmLive=false) is otherwise valid.
	var body struct {
		Action      requestField[string] `json:"action"`
		Reason      requestField[string] `json:"reason"`
		Revision    requestField[int]    `json:"revision"`
		ConfirmLive requestField[bool]   `json:"confirmLive"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Action.value == nil || body.Reason.value == nil || body.Revision.value == nil || body.ConfirmLive.value == nil {
		fail(w, commerce.ErrInvalid)
		return
	}
	input := commerce.RefundInput{
		Action: *body.Action.value, Reason: *body.Reason.value,
		Revision: *body.Revision.value, ConfirmLive: *body.ConfirmLive.value,
	}
	action := contract.RefundInputAction(input.Action)
	if !action.Valid() {
		fail(w, commerce.ErrInvalid)
		return
	}
	if !admin && action != contract.RefundRequest {
		problem(w, 403, "forbidden", "用户只能申请本人订单的退款")
		return
	}
	if !a.checkAfterSalesOrder(w, id) {
		return
	}
	if err := a.orders.ChangeRefund(r.Context(), viewer(r).ID, id, admin, input); err != nil {
		fail(w, err)
		return
	}
	a.afterSales(w, r, id, admin)
}

func (a *API) CompensateOrder(w http.ResponseWriter, r *http.Request, id contract.ResourceID) {
	var body struct {
		RequestID  requestField[string] `json:"requestId"`
		Reason     requestField[string] `json:"reason"`
		Days       requestField[int]    `json:"days"`
		QuotaBytes requestField[string] `json:"quotaBytes"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.RequestID.value == nil || body.Reason.value == nil || body.Days.value == nil || body.QuotaBytes.value == nil {
		fail(w, commerce.ErrInvalid)
		return
	}
	quota, err := strconv.ParseInt(*body.QuotaBytes.value, 10, 64)
	if err != nil || decimal(quota) != *body.QuotaBytes.value || quota < 0 {
		fail(w, commerce.ErrInvalid)
		return
	}
	input := commerce.CompensationInput{
		RequestID: *body.RequestID.value, Reason: *body.Reason.value,
		Days: *body.Days.value, QuotaBytes: quota,
	}
	if !a.checkAfterSalesOrder(w, id) {
		return
	}
	if err = a.orders.Compensate(r.Context(), viewer(r).ID, id, input); err != nil {
		fail(w, err)
		return
	}
	a.afterSales(w, r, id, true)
}
