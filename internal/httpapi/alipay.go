// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"database/sql"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/zhenmakes/paykoi"

	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/payments"
)

func (a *API) CheckoutOrder(w http.ResponseWriter, r *http.Request, id contract.ResourceID) {
	target, err := a.orders.Checkout(r.Context(), id, viewer(r).ID)
	switch {
	case errors.Is(err, payments.ErrDisabled):
		problem(w, 409, "checkout_disabled", "支付宝沙箱已停用，请刷新页面")
	case errors.Is(err, payments.ErrConflict):
		problem(w, 409, "checkout_changed", "渠道配置已变更，请先查询原交易，确认未付款后再重新下单")
	case errors.Is(err, commerce.ErrCheckoutExpired):
		problem(w, 409, "checkout_expiring", "订单剩余时间不足一分钟，无法发起支付")
	case errors.Is(err, paykoi.ErrInvalidRequest):
		problem(w, 400, "invalid_checkout", "请检查订单金额和支付渠道配置")
	default:
		respond(w, contract.Checkout{URL: target}, err)
	}
}

func (a *API) CheckOrderPayment(w http.ResponseWriter, r *http.Request, id contract.ResourceID) {
	o, err := a.orders.CheckAlipay(r.Context(), id, viewer(r).ID)
	switch {
	case errors.Is(err, commerce.ErrUnconfirmed):
		problem(w, 409, "unconfirmed", "支付宝沙箱尚未确认付款，请稍后再查")
	case errors.Is(err, commerce.ErrCheckLater):
		w.Header().Set("Retry-After", "5")
		problem(w, 429, "check_later", "请等待 5 秒再查询")
	case errors.Is(err, commerce.ErrPaymentQuery):
		problem(w, 502, "query_failed", "暂时无法核实支付宝沙箱交易，请稍后查单，勿重复付款")
	default:
		respond(w, orderDTO(o, true), err)
	}
}

// An Alipay callback has no customer session. Authenticate only the signed
// POST body. Never merge query-string fields or echo credentials back.
func (a *API) alipayNotify(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if typ != "application/x-www-form-urlencoded" || err != nil || r.URL.RawQuery != "" || r.ParseForm() != nil {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, "failure")
		return
	}
	if err = a.orders.ReceiveAlipay(r.Context(), r.PostForm); err != nil {
		if errors.Is(err, commerce.ErrSignature) || errors.Is(err, commerce.ErrInvalid) || errors.Is(err, sql.ErrNoRows) {
			w.WriteHeader(http.StatusBadRequest)
		} else {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		_, _ = io.WriteString(w, "failure")
		return
	}
	_, _ = io.WriteString(w, "success")
}
