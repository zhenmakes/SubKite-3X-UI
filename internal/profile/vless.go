// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package profile

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/hex"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

const maxLinkBytes = 8192

type params map[string]string

// Only the active transport and security mode consume their own parameters.
// Leftovers are rejected, so neither format can silently pass on extra options.
func (p params) take(key string) string {
	v := p[key]
	delete(p, key)
	return v
}

func parseLink(raw string) (*url.URL, map[string]any, bool) {
	if len(raw) > maxLinkBytes || !printable(raw) {
		return nil, nil, false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "vless" || u.User == nil || u.Path != "" || !printable(u.Fragment) {
		return nil, nil, false
	}
	id, err := uuid.Parse(u.User.Username())
	if _, password := u.User.Password(); err != nil || password || id == uuid.Nil || !strings.EqualFold(id.String(), u.User.Username()) {
		return nil, nil, false
	}
	host := u.Hostname()
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 || !validHost(host) || net.JoinHostPort(host, strconv.Itoa(port)) != u.Host {
		return nil, nil, false
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, nil, false
	}
	p := params{}
	for k, v := range q {
		if len(v) != 1 || !printable(v[0]) {
			return nil, nil, false
		}
		p[k] = v[0]
	}
	for _, k := range []string{"type", "security", "encryption", "headerType", "allowInsecure", "insecure"} {
		if q.Has(k) && q.Get(k) == "" {
			return nil, nil, false
		}
	}
	if cmp.Or(p.take("encryption"), "none") != "none" || cmp.Or(p.take("headerType"), "none") != "none" {
		return nil, nil, false
	}

	proxy := map[string]any{
		"type": "vless", "server": host, "port": port, "uuid": id.String(), "udp": true,
	}
	switch encoding := p.take("packetEncoding"); encoding {
	case "":
	case "packetaddr", "xudp":
		proxy["packet-encoding"] = encoding
	default:
		return nil, nil, false
	}
	if !p.transport(proxy) || !p.security(proxy) || len(p) != 0 {
		return nil, nil, false
	}

	// Discard the panel's client label and re-encode validated fields only.
	q.Del("allowInsecure")
	q.Del("insecure")
	return &url.URL{
		Scheme: "vless", User: url.User(id.String()), Host: u.Host,
		RawQuery: strings.ReplaceAll(q.Encode(), "+", "%20"),
	}, proxy, true
}

var serviceName = regexp.MustCompile("^[A-Za-z0-9._/-]{0,256}$")

func (p params) transport(proxy map[string]any) bool {
	switch p.take("type") {
	case "", "tcp", "raw":
		proxy["network"] = "tcp"
	case "ws":
		path := cmp.Or(p.take("path"), "/")
		if !validPath(path) {
			return false
		}
		ws := map[string]any{"path": path}
		if host := p.take("host"); host != "" {
			if !validAuthority(host) {
				return false
			}
			ws["headers"] = map[string]string{"Host": host}
		}
		proxy["network"], proxy["ws-opts"] = "ws", ws
	case "grpc":
		service := p.take("serviceName")
		if !serviceName.MatchString(service) || cmp.Or(p.take("mode"), "gun") != "gun" || p.take("authority") != "" {
			return false
		}
		proxy["network"] = "grpc"
		proxy["grpc-opts"] = map[string]string{"grpc-service-name": service}
	default:
		return false
	}
	return true
}

func (p params) security(proxy map[string]any) bool {
	mode := p.take("security")
	flow := p.take("flow")
	switch mode {
	case "", "none":
		proxy["tls"] = false
		return flow == ""
	case "tls", "reality":
		proxy["tls"] = true
		proxy["skip-cert-verify"] = false
	default:
		return false
	}
	for _, k := range []string{"allowInsecure", "insecure"} {
		switch p.take(k) {
		case "", "0", "false":
		default:
			return false
		}
	}
	if flow != "" {
		if flow != "xtls-rprx-vision" || proxy["network"] != "tcp" {
			return false
		}
		proxy["flow"] = flow
	}
	sni := p.take("sni")
	if sni != "" {
		if !validHost(sni) {
			return false
		}
		proxy["servername"] = sni
	}
	if value := p.take("alpn"); value != "" {
		protocols := strings.Split(value, ",")
		for _, protocol := range protocols {
			switch protocol {
			case "h2", "http/1.1", "h3":
			default:
				return false
			}
		}
		proxy["alpn"] = protocols
	}
	switch fp := p.take("fp"); fp {
	case "":
		if mode == "reality" {
			proxy["client-fingerprint"] = "chrome"
		}
	case "chrome", "firefox", "safari", "ios", "android", "edge", "360", "qq", "random":
		proxy["client-fingerprint"] = fp
	default:
		return false
	}
	return mode == "tls" || (sni != "" && p.reality(proxy))
}

func (p params) reality(proxy map[string]any) bool {
	pub, sid := p.take("pbk"), p.take("sid")
	key, err := base64.RawURLEncoding.Strict().DecodeString(pub)
	if err != nil || len(key) != 32 || len(bytes.Trim(key, "\x00")) == 0 {
		return false
	}
	if _, err := hex.DecodeString(sid); err != nil || len(sid) > 16 {
		return false
	}
	// SpiderX is an Xray-only path. Keep it in the URL subscription only.
	if path := p.take("spx"); path != "" && !validPath(path) {
		return false
	}
	opts := map[string]any{"public-key": pub, "short-id": sid}
	const hybrid = "support-x25519mlkem768"
	if value := p.take(hybrid); value != "" {
		if value != "true" && value != "false" {
			return false
		}
		opts[hybrid] = value == "true"
	}
	proxy["reality-opts"] = opts
	return true
}

func printable(value string) bool {
	return utf8.ValidString(value) && strings.IndexFunc(value, func(r rune) bool { return !unicode.IsPrint(r) }) == -1
}

var dnsLabel = regexp.MustCompile("^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$")

func validHost(host string) bool {
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.Zone() == ""
	}
	if len(host) > 253 || strings.Trim(host, "0123456789.") == "" {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if !dnsLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func validAuthority(value string) bool {
	if !strings.Contains(value, ":") {
		return validHost(value)
	}
	host, rawPort, err := net.SplitHostPort(value)
	port, portErr := strconv.Atoi(rawPort)
	return err == nil && portErr == nil && port > 0 && port <= 65535 &&
		validHost(host) && value == net.JoinHostPort(host, strconv.Itoa(port))
}

func validPath(path string) bool {
	u, err := url.ParseRequestURI(path)
	if err != nil || !strings.HasPrefix(path, "/") || strings.ContainsAny(path, " #\\") ||
		!printable(u.Path) || strings.HasPrefix(u.Path, "//") || strings.Contains(u.Path, "\\") {
		return false
	}
	query, err := url.QueryUnescape(u.RawQuery)
	return err == nil && printable(query)
}
