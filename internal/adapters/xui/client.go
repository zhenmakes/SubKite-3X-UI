// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

// Package xui reads 3X-UI status and inventory and manages dedicated clients.
package xui

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"time"
)

// Client's zero value uses the system resolver, dialer and trusted roots.
// Tests substitute a local TLS server behind a synthetic public DNS answer.
type Client struct {
	lookup func(context.Context, string, string) ([]netip.Addr, error)
	dial   func(context.Context, string, string) (net.Conn, error)
	roots  *x509.CertPool
}

type Snapshot struct {
	PanelVersion  string
	XrayVersion   string
	XrayState     string
	UptimeSeconds int64   // -1 when unavailable
	CPUPercent    float64 // -1 when unavailable
	MemoryPercent float64 // -1 when unavailable
}

type failure string

func (f failure) Error() string { return string(f) }

const (
	blocked     failure = "blocked"
	invalid     failure = "invalid"
	denied      failure = "denied"
	unreachable failure = "unreachable"
	timeout     failure = "timeout"
	tlsFailure  failure = "tls"
	maxBody             = 256 << 10
	readTimeout         = 7 * time.Second
)

// ErrorCode exposes only fixed labels. Even errors from net/http can contain
// the secret base path, a redirect target or upstream response data.
func ErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var f failure
	if errors.As(err, &f) {
		return string(f)
	}
	return string(invalid)
}

func networkError(ctx context.Context, err error) failure {
	var ne net.Error
	var cert *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	switch {
	case errors.Is(err, timeout):
		return timeout
	case errors.Is(err, blocked):
		return blocked
	case errors.Is(ctx.Err(), context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
		return timeout
	case errors.As(err, &cert) || errors.As(err, &record):
		return tlsFailure
	default:
		return unreachable
	}
}

type panel struct {
	client http.Client
	origin string
	path   string
	token  string
}

// PublicTransport verifies every DNS answer before connecting to a public
// address. It ignores proxy settings. Callers must disable redirects.
func (c Client) PublicTransport() http.RoundTripper {
	return &http.Transport{
		DialContext:            c.dialPublic,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: c.roots},
		TLSHandshakeTimeout:    5 * time.Second,
		DisableKeepAlives:      true,
		DisableCompression:     true,
		MaxResponseHeaderBytes: 32 << 10,
	}
}

func (c Client) panel(baseURL, token string) (*panel, error) {
	origin, path, err := NormalizeBase(baseURL)
	if err != nil {
		return nil, err
	}
	if len(token) < 16 || len(token) > 512 || strings.IndexFunc(token, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return nil, invalid
	}
	client := http.Client{
		Transport:     c.PublicTransport(),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return &panel{client: client, origin: origin, path: path, token: token}, nil
}

func (p *panel) get(ctx context.Context, endpoint string, limit int64) ([]byte, error) {
	return p.request(ctx, http.MethodGet, endpoint, limit, nil)
}

func (p *panel) request(ctx context.Context, method, endpoint string, limit int64, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, p.origin+p.path+"/panel/api/"+endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, invalid
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+p.token)
	req.Header.Set("Accept", "application/json")
	res, err := p.client.Do(req)
	if err != nil {
		return nil, networkError(ctx, err)
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, denied
	case http.StatusOK:
	default:
		return nil, invalid
	}
	if res.ContentLength > limit {
		return nil, invalid
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, networkError(ctx, err)
	}
	if int64(len(data)) > limit {
		return nil, invalid
	}
	return data, nil
}

// Status makes one bounded GET.
func (c Client) Status(ctx context.Context, baseURL, token string) (Snapshot, error) {
	p, err := c.panel(baseURL, token)
	if err != nil {
		return Snapshot{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	data, err := p.get(ctx, "server/status", maxBody)
	if err != nil {
		return Snapshot{}, err
	}
	return parseStatus(data, token, p.path)
}

// Only read the fields needed for a snapshot. In particular, neither msg nor
// xray.errorMsg is suitable for persistence or for display to administrators.
type status struct {
	PanelVersion string   `json:"panelVersion"`
	Uptime       *int64   `json:"uptime"`
	CPU          *float64 `json:"cpu"`
	Mem          struct {
		Current *uint64 `json:"current"`
		Total   uint64  `json:"total"`
	} `json:"mem"`
	Xray struct {
		State   string `json:"state"`
		Version string `json:"version"`
	} `json:"xray"`
	Unavailable []string `json:"unavailableMetrics"`
}

var versionText = regexp.MustCompile("^[vV]?[0-9]+([.][0-9]+){1,3}([-+][a-zA-Z0-9.+-]+)?$")

func parseStatus(data []byte, token, path string) (Snapshot, error) {
	var response struct {
		Success bool    `json:"success"`
		Obj     *status `json:"obj"`
	}
	if json.Unmarshal(data, &response) != nil || !response.Success || response.Obj == nil {
		return Snapshot{}, invalid
	}
	s := response.Obj
	version := func(v string) string {
		if len(v) > 64 || !versionText.MatchString(v) || strings.Contains(strings.ToLower(v), strings.ToLower(token)) {
			return ""
		}
		for _, segment := range strings.Split(path, "/") {
			if len(segment) >= 4 && strings.Contains(strings.ToLower(v), strings.ToLower(segment)) {
				return ""
			}
		}
		return v
	}
	out := Snapshot{PanelVersion: version(s.PanelVersion), XrayVersion: version(s.Xray.Version),
		XrayState: "unknown", UptimeSeconds: -1, CPUPercent: -1, MemoryPercent: -1}
	switch s.Xray.State {
	case "running", "error":
		out.XrayState = s.Xray.State
	case "stop", "stopped":
		out.XrayState = "stopped"
	}
	if s.Uptime != nil && *s.Uptime >= 0 {
		out.UptimeSeconds = *s.Uptime
	}
	if s.CPU != nil && *s.CPU >= 0 && *s.CPU <= 100 {
		out.CPUPercent = *s.CPU
	}
	if s.Mem.Total != 0 && s.Mem.Current != nil && *s.Mem.Current <= s.Mem.Total {
		out.MemoryPercent = float64(*s.Mem.Current) / float64(s.Mem.Total) * 100
	}
	if out.PanelVersion == "" && out.XrayState == "unknown" && out.UptimeSeconds < 0 {
		return Snapshot{}, invalid
	}
	for _, name := range s.Unavailable {
		switch name {
		case "mem", "memory":
			out.MemoryPercent = -1
		case "cpu":
			out.CPUPercent = -1
		case "uptime":
			out.UptimeSeconds = -1
		}
	}
	return out, nil
}
