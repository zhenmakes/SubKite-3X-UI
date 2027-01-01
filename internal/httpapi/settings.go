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
	"subkite.local/subscriptions/internal/settings"
	"subkite.local/subscriptions/internal/store"
)

func (a *API) GetSite(w http.ResponseWriter, r *http.Request) {
	site, err := a.q.PublicSite(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	out := contract.SiteSettings{
		SiteName: site.SiteName, LogoURL: site.LogoUrl, RegistrationEnabled: site.RegistrationEnabled, OrderingPaused: site.OrderingPaused,
		VerifyRegistration: enabledFlag(site.VerifyRegistration), PasswordRecovery: enabledFlag(site.PasswordRecovery),
	}
	notify, _ := a.orders.PaymentURLs()
	alipay, err := payments.Latest(r.Context(), a.pool)
	if err != nil {
		fail(w, err)
		return
	}
	if alipay.Enabled {
		if alipay.Sandbox {
			out.AlipaySandbox = new(true)
		} else if payments.ValidLiveURL(notify) {
			out.AlipayLive = new(true)
		}
	}
	stripe, err := payments.StripeLatest(r.Context(), a.pool)
	if err != nil {
		fail(w, err)
		return
	}
	if stripe.Enabled {
		if stripe.Sandbox {
			out.StripeSandbox = new(true)
		} else if payments.ValidLiveURL(notify) {
			out.StripeLive = new(true)
		}
	}
	epusdt, err := payments.EpusdtLatest(r.Context(), a.pool)
	if err != nil {
		fail(w, err)
		return
	}
	if epusdt.Enabled && payments.ValidLiveURL(notify) {
		out.EpusdtLive = new(true)
		out.EpusdtOrigin = &epusdt.GatewayURL
	}
	ready, err := a.auth.Initialized(r.Context())
	if !ready {
		out.Initialized = &ready
	}
	respond(w, out, err)
}

func enabledFlag(value bool) *bool {
	if !value {
		return nil
	}
	return &value
}

// Explicitly select response fields. A credential never goes back to a browser.
func settingsView(s store.SiteSetting) contract.AdminSettings {
	return contract.AdminSettings{
		Revision: int(s.Revision), SiteName: s.SiteName, LogoURL: s.LogoUrl, RegistrationEnabled: s.RegistrationEnabled, OrderingPaused: s.OrderingPaused,
		VerifyRegistration: enabledFlag(s.VerifyRegistration), PasswordRecovery: enabledFlag(s.PasswordRecovery),
		SMTP: contract.SMTPSettings{
			Enabled: s.SmtpEnabled, Host: s.SmtpHost, Port: int(s.SmtpPort), TLSMode: contract.SMTPMode(s.SmtpTlsMode),
			Username: s.SmtpUsername, FromAddress: s.SmtpFromAddress, HasPassword: len(s.SmtpPassword) > 0,
		},
	}
}

func (a *API) GetAdminSettings(w http.ResponseWriter, r *http.Request) {
	current, err := a.q.SystemSettings(r.Context())
	respond(w, settingsView(current), err)
}

func (a *API) UpdateAdminSettings(w http.ResponseWriter, r *http.Request) {
	var body contract.UpdateSettingsRequest
	if !readJSON(w, r, &body) {
		return
	}
	why := adminReason(w, body.Reason)
	if why == "" {
		return
	}

	ctx := r.Context()
	var saved store.SiteSetting
	err := a.pool.InTx(ctx, func(tx *sql.Tx) error {
		q := a.q.WithTx(tx)
		old, err := q.SystemSettings(ctx)
		if err != nil {
			return err
		}
		update, err := settings.Prepare(body, old, a.appSecret)
		if err != nil {
			return err
		}
		// The revision condition also catches a competing commit after the read.
		saved, err = q.SaveSettings(ctx, update)
		if errors.Is(err, sql.ErrNoRows) {
			return settings.ErrConflict
		}
		if err != nil {
			return err
		}
		if (old.RegistrationEnabled && !saved.RegistrationEnabled) || (old.VerifyRegistration && !saved.VerifyRegistration) ||
			(old.PasswordRecovery && !saved.PasswordRecovery) || (old.SmtpEnabled && !saved.SmtpEnabled) {
			// Disabling and re-enabling a flow must never resurrect an old code.
			if _, err = tx.ExecContext(ctx, `DELETE FROM auth_email_codes
				WHERE (purpose='register' AND NOT $1) OR (purpose='reset' AND NOT $2) OR (purpose='verify' AND NOT $3)`,
				saved.RegistrationEnabled && saved.VerifyRegistration, saved.PasswordRecovery, saved.SmtpEnabled); err != nil {
				return err
			}
		}
		return adminLog(r, tx, "site", "settings.updated", why)
	})
	var invalid settings.Invalid
	switch {
	case errors.Is(err, settings.ErrConflict):
		problem(w, 409, "settings_conflict", "设置已被其他管理员修改，请重新加载后再编辑")
	case errors.As(err, &invalid):
		problem(w, 400, "invalid_settings", invalid.Error())
	default:
		respond(w, settingsView(saved), err)
	}
}
