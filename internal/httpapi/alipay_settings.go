// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"database/sql"
	"errors"
	"net/http"

	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/payments"
)

func (a *API) alipaySettingsView(s payments.Settings) contract.AlipaySettings {
	notify, back := a.orders.PaymentURLs()
	return contract.AlipaySettings{
		Revision: s.Revision, Enabled: s.Enabled, AppID: s.AppID, SellerID: s.SellerID,
		HasKeys: s.HasKeys(), NotifyURL: notify, ReturnURL: back,
	}
}

func (a *API) GetAlipaySettings(w http.ResponseWriter, r *http.Request) {
	s, err := payments.Latest(r.Context(), a.pool)
	respond(w, a.alipaySettingsView(s), err)
}

func (a *API) UpdateAlipaySettings(w http.ResponseWriter, r *http.Request) {
	// An omitted switch must not turn off an active channel. Empty identifiers
	// are valid for the initial unconfigured state only.
	var input struct {
		contract.UpdateAlipaySettings
		Enabled  *bool   `json:"enabled"`
		AppID    *string `json:"appId"`
		SellerID *string `json:"sellerId"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if input.Enabled == nil || input.AppID == nil || input.SellerID == nil {
		problem(w, 400, "invalid_settings", "请提交完整的支付宝沙箱配置")
		return
	}
	body := input.UpdateAlipaySettings
	body.Enabled, body.AppID, body.SellerID = *input.Enabled, *input.AppID, *input.SellerID
	why := adminReason(w, body.Reason)
	if why == "" {
		return
	}

	if body.Enabled {
		// The origin is validated at startup. PayKoi limits each URL to
		// 256 bytes, including the order UUID added at checkout.
		notify, back := a.orders.PaymentURLs()
		if notify == "" || back == "" || len(notify) > 256 || len(back)+len("&order=")+36 > 256 {
			problem(w, 400, "invalid_settings", "支付宝回调地址未配置或过长，请检查用户站点地址")
			return
		}
	}

	var saved payments.Settings
	ctx := r.Context()
	err := a.pool.InTx(ctx, func(tx *sql.Tx) error {
		var err error
		saved, err = payments.Save(ctx, tx, a.appSecret, body)
		if err != nil {
			return err
		}
		return adminLog(r, tx, "alipay", "payment.alipay_settings", why)
	})
	var invalid payments.Invalid
	switch {
	case errors.Is(err, payments.ErrConflict):
		problem(w, 409, "settings_conflict", "支付配置已被其他管理员修改，请重新加载后再编辑")
	case errors.As(err, &invalid):
		problem(w, 400, "invalid_settings", invalid.Error())
	default:
		respond(w, a.alipaySettingsView(saved), err)
	}
}
