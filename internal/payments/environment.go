// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package payments

import (
	"net/url"

	"subkite.local/subscriptions/internal/adapters/xui"
)

// ValidLiveURL checks only the server-configured origin. No DNS or outbound
// calls are made during validation. Return URLs may include a query string.
func ValidLiveURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Scheme != "https" || u.Host == "" {
		return false
	}
	_, _, err = xui.NormalizeBase(u.Scheme + "://" + u.Host)
	return err == nil
}

// Legacy clients never selected an environment. They may update an existing
// sandbox but must not accidentally move or edit an active live configuration.
func paymentEnvironment(wasSandbox, enabled bool, sandbox, confirmLive *bool) (bool, error) {
	if sandbox == nil && !wasSandbox {
		return false, Invalid("请明确选择支付环境")
	}
	test := sandbox == nil || *sandbox
	if !test && enabled && (confirmLive == nil || !*confirmLive) {
		return false, Invalid("启用正式支付前请确认将产生真实收款")
	}
	return test, nil
}

// Preserve the sandbox derivation labels of existing encrypted revisions.
// Changing only the environment column must make authentication fail.
func credentialPurpose(channel string, sandbox bool) string {
	if sandbox {
		return channel + "-sandbox"
	}
	return channel + "-live"
}
