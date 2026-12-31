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
	"net/url"

	"github.com/zhenmakes/paykoi"

	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/payments"
)

func (a *API) CheckoutOrder(w http.ResponseWriter, r *http.Request, id contract.ResourceID, params contract.CheckoutOrderParams) {
	// A malformed or ambiguous choice must never silently select desktop.
	method := contract.Desktop
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || query.Has("method") && (len(query["method"]) != 1 || params.Method == nil || !params.Method.Valid()) {
		problem(w, 400, "invalid_method", "请选择有效的支付方式")
		return
	}
	if params.Method != nil {
		method = *params.Method
	}
	if query.Has("live") && (len(query["live"]) != 1 || params.Live == nil || (query.Get("live") != "true" && query.Get("live") != "false")) {
		problem(w, 400, "invalid_environment", "请确认支付环境")
		return
	}
	live := params.Live != nil && *params.Live
	target, err := a.orders.CheckoutInEnvironment(r.Context(), id, viewer(r).ID, string(method), live)
	switch {
	case errors.Is(err, payments.ErrDisabled):
		problem(w, 409, "checkout_disabled", "该支付渠道已停用，请刷新页面")
	case errors.Is(err, commerce.ErrChannelBound):
		problem(w, 409, "checkout_bound", "该订单已绑定其他渠道或环境，请先核实原交易")
	case errors.Is(err, commerce.ErrStripeWindow):
		problem(w, 409, "stripe_expiring", "首次打开 Stripe 收银台需至少剩余 31 分钟，请先确认原订单未付款")
	case errors.Is(err, payments.ErrConflict):
		problem(w, 409, "checkout_changed", "渠道配置已变更，请先查询原交易，确认未付款后再重新下单")
	case errors.Is(err, commerce.ErrCheckoutExpired):
		problem(w, 409, "checkout_expiring", "订单剩余时间不足一分钟，无法发起支付")
	case errors.Is(err, commerce.ErrEpusdtExpired):
		problem(w, 409, "epusdt_expired", "EPUSDT 收银台已过期，请先核实原交易，勿重复付款")
	case errors.Is(err, commerce.ErrCheckoutPermission):
		problem(w, 409, "checkout_permission", "支付宝未授权扫码支付，请联系管理员核对当面付权限，或改用网站支付")
	case errors.Is(err, commerce.ErrCheckoutUnavailable) && method == contract.Epusdt:
		problem(w, 502, "checkout_unavailable", "未取得 EPUSDT 收银台地址，请联系管理员核对原单，勿重复付款")
	case errors.Is(err, commerce.ErrCheckoutUnavailable):
		problem(w, 502, "checkout_unavailable", "暂时无法获取收银台，请先查询原订单，避免重复付款")
	case errors.Is(err, paykoi.ErrInvalidRequest):
		problem(w, 400, "invalid_checkout", "请检查订单金额和支付渠道配置")
	case err != nil:
		fail(w, err)
	default:
		result := contract.Checkout{Method: method, ExpiresAt: target.ExpiresAt}
		if live {
			result.Live = new(true)
		}
		if method == contract.Qr {
			result.QRCode = &target.QRCode
		} else {
			result.URL = &target.URL
		}
		respond(w, result, nil)
	}
}

func (a *API) CheckOrderPayment(w http.ResponseWriter, r *http.Request, id contract.ResourceID) {
	o, err := a.orders.CheckPayment(r.Context(), id, viewer(r).ID)
	switch {
	case errors.Is(err, commerce.ErrUnconfirmed):
		problem(w, 409, "unconfirmed", "支付渠道尚未确认付款，请稍后再查")
	case errors.Is(err, commerce.ErrEpusdtConfirming):
		problem(w, 409, "unconfirmed", "正在等待 EPUSDT 确认到账，请勿重复付款")
	case errors.Is(err, commerce.ErrEpusdtExpired):
		problem(w, 409, "epusdt_expired", "EPUSDT 收银台已过期，已转账请联系管理员核对")
	case errors.Is(err, commerce.ErrEpusdtReview):
		problem(w, 409, "epusdt_review", "EPUSDT 交易需要人工核对，请联系管理员，勿重复付款")
	case errors.Is(err, commerce.ErrCheckLater):
		w.Header().Set("Retry-After", "5")
		problem(w, 429, "check_later", "请等待 5 秒再查询")
	case errors.Is(err, commerce.ErrPaymentQuery):
		problem(w, 502, "query_failed", "暂时无法核实交易，请稍后查单，勿重复付款")
	default:
		a.respondOrder(w, r, o, err)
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
