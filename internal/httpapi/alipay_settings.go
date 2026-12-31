// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/payments"
)

// Payment flags and credentials must be unambiguous. Only omission permits
// compatibility defaults or retaining the selected environment's credentials.
type paymentField[T bool | string] struct{ value *T }

func (field *paymentField[T]) UnmarshalJSON(data []byte) error {
	if field.value != nil || json.Unmarshal(data, &field.value) != nil || field.value == nil {
		return errors.New("invalid or duplicate payment setting")
	}
	return nil
}

func paymentAuditReason(why string, sandbox *bool, enabled bool) string {
	if sandbox == nil {
		return why
	}
	mode, state := "正式", "停用"
	if *sandbox {
		mode = "沙箱"
	}
	if enabled {
		state = "启用"
	}
	return "【" + mode + " · " + state + "】" + why
}

func (a *API) alipaySettingsView(s, other payments.Settings) contract.AlipaySettings {
	notify, back := a.orders.PaymentURLs()
	out := contract.AlipaySettings{
		Revision: s.Revision, Enabled: s.Enabled, AppID: s.AppID, SellerID: s.SellerID,
		Sandbox: &s.Sandbox, HasKeys: s.HasKeys(), NotifyURL: notify, ReturnURL: back,
	}
	if other.HasKeys() {
		out.Alternate = &contract.AlipayCredentialSummary{AppID: other.AppID, SellerID: other.SellerID, HasKeys: true}
	}
	return out
}

func (a *API) GetAlipaySettings(w http.ResponseWriter, r *http.Request) {
	s, err := payments.Latest(r.Context(), a.pool)
	if err != nil {
		fail(w, err)
		return
	}
	other, err := s.Alternate(r.Context(), a.pool)
	respond(w, a.alipaySettingsView(s, other), err)
}

func (a *API) UpdateAlipaySettings(w http.ResponseWriter, r *http.Request) {
	// An omitted switch must not turn off an active channel. Empty identifiers
	// are valid for the initial unconfigured state only.
	var input struct {
		contract.UpdateAlipaySettings
		Enabled         paymentField[bool]   `json:"enabled"`
		Sandbox         paymentField[bool]   `json:"sandbox"`
		ConfirmLive     paymentField[bool]   `json:"confirmLive"`
		PrivateKey      paymentField[string] `json:"privateKey"`
		AlipayPublicKey paymentField[string] `json:"alipayPublicKey"`
		AppID           *string              `json:"appId"`
		SellerID        *string              `json:"sellerId"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if input.Enabled.value == nil || input.AppID == nil || input.SellerID == nil {
		problem(w, 400, "invalid_settings", "请提交完整的支付宝配置")
		return
	}
	body := input.UpdateAlipaySettings
	body.Enabled, body.AppID, body.SellerID = *input.Enabled.value, *input.AppID, *input.SellerID
	body.Sandbox, body.ConfirmLive = input.Sandbox.value, input.ConfirmLive.value
	body.PrivateKey, body.AlipayPublicKey = input.PrivateKey.value, input.AlipayPublicKey.value
	why := adminReason(w, body.Reason)
	if why == "" {
		return
	}

	if body.Enabled {
		// The origin is validated at startup. PayKoi limits each URL to
		// 256 bytes, including the order UUID added at checkout.
		notify, back := a.orders.PaymentURLs()
		if body.Sandbox != nil && !*body.Sandbox && (!payments.ValidLiveURL(notify) || !payments.ValidLiveURL(back)) {
			problem(w, 400, "invalid_settings", "正式支付需要公网 HTTPS 用户站点地址")
			return
		}
		if notify == "" || back == "" || len(notify) > 256 || len(back)+len("&order=")+36 > 256 {
			problem(w, 400, "invalid_settings", "支付宝回调地址未配置或过长，请检查用户站点地址")
			return
		}
	}

	var saved, other payments.Settings
	ctx := r.Context()
	err := a.pool.InTx(ctx, func(tx *sql.Tx) error {
		var err error
		saved, err = payments.Save(ctx, tx, a.appSecret, body)
		if err != nil {
			return err
		}
		other, err = saved.Alternate(ctx, tx)
		if err != nil {
			return err
		}
		return adminLog(r, tx, "alipay", "payment.alipay_settings", paymentAuditReason(why, body.Sandbox, body.Enabled))
	})
	var invalid payments.Invalid
	switch {
	case errors.Is(err, payments.ErrConflict):
		problem(w, 409, "settings_conflict", "支付配置已被其他管理员修改，请重新加载后再编辑")
	case errors.As(err, &invalid):
		problem(w, 400, "invalid_settings", invalid.Error())
	default:
		respond(w, a.alipaySettingsView(saved, other), err)
	}
}
