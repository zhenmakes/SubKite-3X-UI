// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package xui

import (
	"context"
	"encoding/json"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ClientLinks preserves the panel's order (ascending inbound ID in v3.13).
// The caller checks the expected ports before ordering links for the user.
// These URLs contain credentials. Never log them or fetch their destinations.
func (c Client) ClientLinks(ctx context.Context, base, token string, want ClientTarget) ([]string, error) {
	if !want.valid() || !want.Enabled || want.ForceApply {
		return nil, invalid
	}
	p, err := c.panel(base, token)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	got, err := p.inspect(ctx, want)
	if err != nil {
		return nil, err
	}
	if !got.Matches || got.used < 0 || got.used >= want.Quota {
		return nil, invalid
	}
	data, err := p.get(ctx, "clients/links/"+want.Email, maxBody)
	if err != nil {
		return nil, err
	}
	var reply struct {
		Success bool     `json:"success"`
		Obj     []string `json:"obj"`
	}
	if json.Unmarshal(data, &reply) != nil || !reply.Success || len(reply.Obj) != len(want.InboundIDs) {
		return nil, invalid
	}
	seen := make(map[string]bool, len(reply.Obj))
	for _, link := range reply.Obj {
		endpoint := p.linkEndpoint(link, want)
		if endpoint == "" || seen[endpoint] {
			return nil, invalid
		}
		seen[endpoint] = true
	}
	return reply.Obj, nil
}

func (p *panel) linkEndpoint(link string, want ClientTarget) string {
	if len(link) > 8192 || !strings.HasPrefix(link, "vless://"+want.UUID+"@") {
		return ""
	}
	u, err := url.Parse(link)
	if err != nil || u.User == nil || u.User.String() != want.UUID || u.Path != "" {
		return ""
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	if err != nil || port == 0 || net.JoinHostPort(u.Hostname(), strconv.FormatUint(port, 10)) != u.Host {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if ip, err := netip.ParseAddr(host); err == nil {
		if !public(ip) || ip.Is4In6() || ip.Is6() != strings.HasPrefix(u.Host, "[") {
			return ""
		}
		host = ip.String()
	} else if strings.HasPrefix(u.Host, "[") || !validDomain(host) {
		return ""
	}
	decoded, err := url.PathUnescape(link)
	if err != nil || !utf8.ValidString(decoded) || strings.IndexFunc(decoded, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return ""
	}
	lower := strings.ToLower(decoded)
	if strings.Contains(lower, strings.ToLower(p.token)) || strings.Contains(lower, want.SubID) {
		return ""
	}
	for _, segment := range strings.Split(p.path, "/") {
		if len(segment) >= 4 && strings.Contains(lower, strings.ToLower(segment)) {
			return ""
		}
	}
	return net.JoinHostPort(host, u.Port())
}
