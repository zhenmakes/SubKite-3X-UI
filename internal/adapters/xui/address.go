// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package xui

import (
	"context"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// IsGlobalUnicast also accepts private, test and special-use networks.
// Restrict IPv6 to allocated global addresses, excluding transition ranges.
var globalV6 = netip.MustParsePrefix("2000::/3")
var excluded = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("168.63.129.16/32"), // Azure platform services
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.31.196.0/24"),
	netip.MustParsePrefix("192.52.193.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("192.175.48.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("2620:4f:8000::/48"),
	netip.MustParsePrefix("3fff::/20"),
}

func public(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.Zone() != "" || (addr.Is6() && !globalV6.Contains(addr)) {
		return false
	}
	for _, p := range excluded {
		if p.Contains(addr) {
			return false
		}
	}
	return true
}

var label = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")
var webPath = regexp.MustCompile("^(/[a-zA-Z0-9._~-]+)*$")

func validDomain(host string) bool {
	labels := strings.Split(host, ".")
	suffix := labels[len(labels)-1]
	if len(labels) < 2 || len(host) > 253 || suffix == "" || suffix[0] < 'a' || suffix[0] > 'z' {
		return false
	}
	switch suffix {
	case "localhost", "local", "internal", "lan", "arpa", "onion":
		return false
	}
	for _, l := range labels {
		if !label.MatchString(l) {
			return false
		}
	}
	return true
}

// NormalizeBase keeps the public origin separate from the private panel prefix.
// No lookup or request is made while saving configuration.
func NormalizeBase(raw string) (origin, path string, err error) {
	raw = strings.TrimSpace(raw)
	u, e := url.Parse(raw)
	if e != nil || len(raw) > 1024 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		strings.ContainsAny(raw, "?#%\\") || strings.HasSuffix(u.Host, ":") {
		return "", "", blocked
	}
	host := strings.ToLower(u.Hostname())
	if addr, e := netip.ParseAddr(host); e == nil {
		if !public(addr) || addr.Is4In6() || addr.Is6() != strings.HasPrefix(u.Host, "[") {
			return "", "", blocked
		}
		host = addr.String()
		if addr.Is6() {
			host = "[" + host + "]"
		}
	} else if strings.HasPrefix(u.Host, "[") || !validDomain(host) {
		return "", "", blocked
	}
	if p := u.Port(); p != "" {
		port, e := strconv.ParseUint(p, 10, 16)
		if e != nil || port == 0 {
			return "", "", blocked
		}
		if port != 443 {
			host += ":" + strconv.FormatUint(port, 10)
		}
	}
	path = strings.TrimSuffix(u.Path, "/")
	if !webPath.MatchString(path) || strings.Contains(strings.ToLower(path)+"/", "/panel/api/") {
		return "", "", blocked
	}
	for _, segment := range strings.Split(path, "/") {
		if segment == "." || segment == ".." {
			return "", "", blocked
		}
	}
	return "https://" + host, path, nil
}

// Validate every answer, then dial a numeric address directly. The original
// name remains on the request for certificate verification and the Host header.
func (c Client) dialPublic(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, blocked
	}
	addr, err := netip.ParseAddr(host)
	ips := []netip.Addr{addr}
	if err != nil {
		lookup := c.lookup
		if lookup == nil {
			lookup = net.DefaultResolver.LookupNetIP
		}
		ips, err = lookup(ctx, "ip", host+".")
		if err != nil {
			return nil, networkError(ctx, err)
		}
		if len(ips) == 0 {
			return nil, unreachable
		}
	}
	for _, ip := range ips {
		if !public(ip) {
			return nil, blocked
		}
	}
	dial := c.dial
	if dial == nil {
		dial = (&net.Dialer{Timeout: 3 * time.Second}).DialContext
	}
	var lastErr error
	for _, ip := range ips {
		conn, err := dial(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			break
		}
	}
	return nil, networkError(ctx, lastErr)
}
