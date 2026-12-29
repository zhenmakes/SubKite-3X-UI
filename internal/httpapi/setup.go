// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"subkite.local/subscriptions/internal/auth"
	"subkite.local/subscriptions/internal/contract"
)

type SetupConfig struct {
	Token     string
	PublicURL string
	// LocalProxy is explicitly enabled for the private Compose network
	// where only the web container publishes a loopback port.
	LocalProxy bool
}

func localHost(host string) bool {
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	ip, err := netip.ParseAddr(strings.TrimSuffix(strings.TrimPrefix(host, "["), "]"))
	return strings.EqualFold(host, "localhost") || (err == nil && ip.IsLoopback())
}

// A loopback Host alone does not prove locality. Never use client-provided
// forwarding headers to authorize token-free setup on a public deployment.
func (c SetupConfig) allowed(r *http.Request) bool {
	if c.Token != "" {
		return true
	}
	if c.PublicURL != "" {
		u, err := url.Parse(c.PublicURL)
		if err != nil || !localHost(u.Host) {
			return false
		}
	}
	if !localHost(r.Host) {
		return false
	}
	addr, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	peer := addr.Addr()
	if c.LocalProxy {
		forwarded := r.Header.Get("X-Forwarded-Host")
		return (peer.IsLoopback() || peer.IsPrivate()) && (forwarded == "" || localHost(forwarded))
	}
	return peer.IsLoopback() && r.Header.Get("Forwarded") == "" &&
		r.Header.Get("X-Forwarded-For") == "" && r.Header.Get("X-Forwarded-Host") == ""
}

func (a *API) GetSetup(w http.ResponseWriter, r *http.Request) {
	initialized, err := a.auth.Initialized(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	respond(w, contract.SetupStatus{
		Initialized:     initialized,
		Database:        a.pool.DriverName(),
		TokenRequired:   !initialized && a.setup.Token != "",
		WebSetupAllowed: !initialized && a.setup.allowed(r),
	}, nil)
}

func (a *API) CompleteSetup(w http.ResponseWriter, r *http.Request) {
	ready, err := a.auth.Initialized(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	if ready {
		setupComplete(w)
		return
	}
	if !a.setup.allowed(r) {
		problem(w, 403, "setup_forbidden", "请通过本机入口安装，或配置安装令牌后重启服务")
		return
	}
	var body contract.SetupRequest
	if !readJSON(w, r, &body) {
		return
	}
	var token string
	if body.Token != nil {
		token = *body.Token
	}
	user, err := a.auth.Setup(w, r, body.Email, body.Password, token, a.setup.Token)
	switch {
	case errors.Is(err, auth.ErrSetupComplete):
		setupComplete(w)
	case errors.Is(err, auth.ErrSetupToken):
		problem(w, 403, "invalid_token", "请检查安装令牌")
	case errors.Is(err, auth.ErrConflict):
		problem(w, 409, "account_exists", "该邮箱已被使用，请更换管理员邮箱")
	default:
		respond(w, user, err)
	}
}

func setupComplete(w http.ResponseWriter) {
	problem(w, 409, "setup_complete", "系统已完成安装，请使用已有账号登录")
}
