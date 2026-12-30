// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

// Package profile renders an authorized subscriber's selected VLESS lines.
// It does no network I/O. Callers must establish ownership before rendering.
package profile

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"subkite.local/subscriptions/internal/lines"
)

// Parser errors may contain an entire link, including customer credentials.
var errInvalid = errors.New("invalid or unsupported subscription profile")

// Render pairs a single panel client's links with its ordered snapshot names.
// A single unsupported line invalidates the whole response in both formats.
func Render(links, names []string, format string) ([]byte, error) {
	if len(links) == 0 || len(links) > lines.Max || len(links) != len(names) ||
		(format != "" && format != "mihomo" && format != "base64") {
		return nil, errInvalid
	}

	var buf bytes.Buffer
	var urls []string
	enc := json.NewEncoder(&buf)
	buf.WriteString("mode: rule\nproxies:\n")
	seen := make(map[string]bool)
	var clientID string
	for i, raw := range links {
		name := names[i]
		if !lines.ValidName(name) || reserved(name) || seen[name] {
			return nil, errInvalid
		}
		seen[name] = true
		u, proxy, ok := parseLink(raw)
		if !ok || (i > 0 && u.User.Username() != clientID) {
			return nil, errInvalid
		}
		clientID = u.User.Username()
		if format == "base64" {
			fragment := strings.ReplaceAll(url.QueryEscape(name), "+", "%20")
			urls = append(urls, u.String()+"#"+fragment)
			continue
		}
		proxy["name"] = name
		buf.WriteString("  - ")
		if err := enc.Encode(proxy); err != nil {
			return nil, errInvalid
		}
	}
	if format == "base64" {
		return []byte(base64.StdEncoding.EncodeToString([]byte(strings.Join(urls, "\n")))), nil
	}

	// JSON flow collections keep even YAML punctuation in names and paths
	// inside quoted scalar values. The only group is a manual selector.
	buf.WriteString("proxy-groups:\n  - name: PROXY\n    type: select\n    proxies: ")
	if err := enc.Encode(names); err != nil {
		return nil, errInvalid
	}
	buf.WriteString("rules:\n  - MATCH,PROXY\n")
	return buf.Bytes(), nil
}

func reserved(name string) bool {
	switch strings.ToUpper(name) {
	case "PROXY", "DIRECT", "GLOBAL", "REJECT", "REJECT-DROP", "PASS", "PASS-RULE", "COMPATIBLE":
		return true
	}
	return false
}
