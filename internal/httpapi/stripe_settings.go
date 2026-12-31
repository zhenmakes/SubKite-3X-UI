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
	"net/url"

	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/payments"
)

func (a *API) stripeSettingsView(s, other payments.StripeSettings) contract.StripeSettings {
	webhook, back := a.orders.StripeURLs()
	out := contract.StripeSettings{
		Revision: s.Revision, Enabled: s.Enabled, Sandbox: &s.Sandbox, HasKey: s.HasKey(),
		HasWebhookSecret: s.HasWebhookSecret, WebhookURL: webhook, ReturnURL: back,
	}
	if other.HasKey() {
		out.Alternate = &contract.StripeCredentialSummary{HasKey: true, HasWebhookSecret: other.HasWebhookSecret}
	}
	return out
}

func (a *API) GetStripeSettings(w http.ResponseWriter, r *http.Request) {
	s, err := payments.StripeLatest(r.Context(), a.pool)
	if err != nil {
		fail(w, err)
		return
	}
	other, err := s.Alternate(r.Context(), a.pool)
	respond(w, a.stripeSettingsView(s, other), err)
}

// The configured customer origin is validated at startup. Match PayKoi's
// additional restriction on HTTP return URLs for local development.
func validStripeURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Hostname() == "" {
		return false
	}
	return u.Scheme == "https" || (u.Scheme == "http" &&
		(u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))
}

func (a *API) UpdateStripeSettings(w http.ResponseWriter, r *http.Request) {
	var input struct {
		contract.UpdateStripeSettings
		Enabled       paymentField[bool]   `json:"enabled"`
		Sandbox       paymentField[bool]   `json:"sandbox"`
		ConfirmLive   paymentField[bool]   `json:"confirmLive"`
		APIKey        paymentField[string] `json:"apiKey"`
		WebhookSecret paymentField[string] `json:"webhookSecret"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if input.Enabled.value == nil {
		problem(w, 400, "invalid_settings", "请提交完整的 Stripe 配置")
		return
	}
	body := input.UpdateStripeSettings
	body.Enabled, body.APIKey, body.WebhookSecret = *input.Enabled.value, input.APIKey.value, input.WebhookSecret.value
	body.Sandbox, body.ConfirmLive = input.Sandbox.value, input.ConfirmLive.value
	why := adminReason(w, body.Reason)
	if why == "" {
		return
	}
	if body.Enabled {
		webhook, back := a.orders.StripeURLs()
		if body.Sandbox != nil && !*body.Sandbox && (!payments.ValidLiveURL(webhook) || !payments.ValidLiveURL(back)) {
			problem(w, 400, "invalid_settings", "正式支付需要公网 HTTPS 用户站点地址")
			return
		}
		if !validStripeURL(webhook) || !validStripeURL(back) {
			problem(w, 400, "invalid_settings", "Stripe 需要 HTTPS 用户站点地址，本机回环地址可使用 HTTP")
			return
		}
	}
	var saved, other payments.StripeSettings
	ctx := r.Context()
	err := a.pool.InTx(ctx, func(tx *sql.Tx) error {
		var err error
		saved, err = payments.SaveStripe(ctx, tx, a.appSecret, body)
		if err != nil {
			return err
		}
		other, err = saved.Alternate(ctx, tx)
		if err != nil {
			return err
		}
		return adminLog(r, tx, "stripe", "payment.stripe_settings", paymentAuditReason(why, body.Sandbox, body.Enabled))
	})
	var invalid payments.Invalid
	switch {
	case errors.Is(err, payments.ErrConflict):
		problem(w, 409, "settings_conflict", "支付配置已被其他管理员修改，请重新加载后再编辑")
	case errors.As(err, &invalid):
		problem(w, 400, "invalid_settings", invalid.Error())
	default:
		respond(w, a.stripeSettingsView(saved, other), err)
	}
}
