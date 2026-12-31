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

func (a *API) epusdtSettingsView(s payments.EpusdtSettings) contract.EpusdtSettings {
	notify, back := a.orders.EpusdtURLs()
	return contract.EpusdtSettings{
		Revision: s.Revision, Enabled: s.Enabled, GatewayURL: s.GatewayURL, PID: s.PID,
		HasSecret: s.HasSecret(), NotifyURL: notify, ReturnURL: back,
	}
}

func (a *API) GetEpusdtSettings(w http.ResponseWriter, r *http.Request) {
	s, err := payments.EpusdtLatest(r.Context(), a.pool)
	respond(w, a.epusdtSettingsView(s), err)
}

func (a *API) UpdateEpusdtSettings(w http.ResponseWriter, r *http.Request) {
	var input struct {
		contract.UpdateEpusdtSettings
		Enabled     paymentField[bool]   `json:"enabled"`
		ConfirmLive paymentField[bool]   `json:"confirmLive"`
		GatewayURL  paymentField[string] `json:"gatewayUrl"`
		PID         paymentField[string] `json:"pid"`
		SecretKey   paymentField[string] `json:"secretKey"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if input.Enabled.value == nil || input.GatewayURL.value == nil || input.PID.value == nil {
		problem(w, 400, "invalid_settings", "请提交完整的 EPUSDT 配置")
		return
	}
	body := input.UpdateEpusdtSettings
	body.Enabled, body.ConfirmLive = *input.Enabled.value, input.ConfirmLive.value
	body.GatewayURL, body.PID, body.SecretKey = *input.GatewayURL.value, *input.PID.value, input.SecretKey.value
	why := adminReason(w, body.Reason)
	if why == "" {
		return
	}
	if body.Enabled {
		notify, back := a.orders.EpusdtURLs()
		if !payments.ValidLiveURL(notify) || !payments.ValidLiveURL(back) {
			problem(w, 400, "invalid_settings", "正式支付需要公网 HTTPS 用户站点地址")
			return
		}
	}
	var saved payments.EpusdtSettings
	ctx := r.Context()
	err := a.pool.InTx(ctx, func(tx *sql.Tx) error {
		var err error
		saved, err = payments.SaveEpusdt(ctx, tx, a.appSecret, body)
		if err != nil {
			return err
		}
		return adminLog(r, tx, "epusdt", "payment.epusdt_settings", paymentAuditReason(why, new(false), body.Enabled))
	})
	var invalid payments.Invalid
	switch {
	case errors.Is(err, payments.ErrConflict):
		problem(w, 409, "settings_conflict", "支付配置已被其他管理员修改，请重新加载后再编辑")
	case errors.As(err, &invalid):
		problem(w, 400, "invalid_settings", invalid.Error())
	default:
		respond(w, a.epusdtSettingsView(saved), err)
	}
}
