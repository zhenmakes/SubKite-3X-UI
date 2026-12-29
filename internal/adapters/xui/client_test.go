// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package xui

import (
	"context"
	"crypto/x509"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestNormalizeBase(t *testing.T) {
	for _, tc := range []struct{ raw, origin, path string }{
		{"https://Example.ORG:443/", "https://example.org", ""},
		{"https://example.org:8443/ops/As-9_z.3~/", "https://example.org:8443", "/ops/As-9_z.3~"},
		{"https://[2606:4700:4700::1111]:9443", "https://[2606:4700:4700::1111]:9443", ""},
	} {
		origin, path, err := NormalizeBase(tc.raw)
		require.NoError(t, err)
		require.Equal(t, tc.origin, origin)
		require.Equal(t, tc.path, path)
	}
	for _, raw := range []string{
		"", "http://example.org", "https://user:private@example.org", "https://example.org#",
		"https://example.org/path?secret", "https://example.org/../path", "https://example.org/p//x",
		"https://example.org/panel/api", "https://example.org/prefix/panel/API/server/status",
		"https://example.org/%2e%2e", "https://example.org:65536", "https://example.org:0",
		"https://example.org/\\evil", "https://localhost", "https://app.localhost",
		"https://db.local", "https://internal", "https://[example.org]", "https://127.1",
		"https://0.0.0.0", "https://10.0.0.1", "https://127.0.0.1", "https://172.16.0.1",
		"https://192.168.0.1", "https://100.64.0.1", "https://169.254.169.254", "https://192.0.2.1",
		"https://198.18.0.1", "https://198.51.100.1", "https://203.0.113.123", "https://255.255.255.255",
		"https://[::1]", "https://[::ffff:127.0.0.1]", "https://[2001:db8::1]",
		"https://[2002:0a00::1]", "https://[64:ff9b::a00:1]", "https://[fc00::1]",
	} {
		origin, path, err := NormalizeBase(raw)
		require.Equal(t, "blocked", ErrorCode(err), raw)
		require.Empty(t, origin)
		require.Empty(t, path)
	}
}

// The numeric IP never leaves this process. The test dialer sends the TLS
// connection only to a disposable loopback listener with a test certificate.
func localClient(t *testing.T, handler http.HandlerFunc) Client {
	t.Helper()
	server := httptest.NewUnstartedServer(handler)
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	t.Cleanup(server.Close)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	return Client{
		roots: roots,
		lookup: func(_ context.Context, network, host string) ([]netip.Addr, error) {
			if network != "ip" || host != "example.com." {
				return nil, blocked
			}
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
		dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if addr != "93.184.216.34:8443" {
				return nil, blocked
			}
			return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
		},
	}
}

const base = "https://example.com:8443/hidden/"
const token = "synthetic-credential"

func TestServerStatus(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	var count atomic.Int32
	client := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		if r.Method != "GET" || r.URL.RequestURI() != "/hidden/panel/api/server/status" ||
			r.Header.Get("Authorization") != "Bearer "+token || r.Host != "example.com:8443" || r.TLS.ServerName != "example.com" {
			t.Error("unexpected status request")
			return
		}
		fmt.Fprint(w, `{"success":true,"msg":"not for display","obj":{"panelVersion":"v3.13.0","uptime":2700,"cpu":8.5,"mem":{"current":128,"total":512},"xray":{"state":"stop","version":"26.3.1","errorMsg":"hidden"}}}`)
	})
	got, err := client.Status(t.Context(), base, token)
	require.NoError(t, err)
	require.Equal(t, Snapshot{PanelVersion: "v3.13.0", UptimeSeconds: 2700, CPUPercent: 8.5, MemoryPercent: 25, XrayState: "stopped", XrayVersion: "26.3.1"}, got)
	require.EqualValues(t, 1, count.Load())
}

func TestConnectionFailures(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body, code string
	}{
		{"unauthorized", 401, token, "denied"},
		{"forbidden", 403, token, "denied"},
		{"no redirect", 302, "", "invalid"},
		{"server error", 500, token, "invalid"},
		{"html", 200, "<html>login</html>", "invalid"},
		{"false", 200, `{"success":false,"msg":"sensitive"}`, "invalid"},
		{"empty", 200, `{"success":true,"obj":{}}`, "invalid"},
		{"trailing", 200, `{"success":true,"obj":{"uptime":10}}{}`, "invalid"},
		{"oversize", 200, `{"success":true,"obj":{"uptime":10}}` + strings.Repeat(" ", maxBody), "invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			client := localClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if tc.status == 302 {
					w.Header().Set("Location", "/other")
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			})
			_, err := client.Status(t.Context(), base, token)
			require.Equal(t, tc.code, ErrorCode(err))
			require.EqualError(t, err, tc.code)
			require.EqualValues(t, 1, calls.Load())
		})
	}
}

func TestBlockedBeforeDial(t *testing.T) {
	for _, ip := range []string{"10.0.0.1", "169.254.169.254", "::ffff:127.0.0.1", "fd00::1", "2001:db8::1"} {
		var dials atomic.Int32
		client := Client{
			lookup: func(context.Context, string, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr("93.184.216.34"), netip.MustParseAddr(ip)}, nil
			},
			dial: func(context.Context, string, string) (net.Conn, error) { dials.Add(1); return nil, unreachable },
		}
		_, err := client.Status(t.Context(), base, token)
		require.Equal(t, "blocked", ErrorCode(err))
		require.Zero(t, dials.Load())
	}
}

func TestTrustAndTimeout(t *testing.T) {
	client := localClient(t, func(w http.ResponseWriter, r *http.Request) { t.Error("must not reach HTTP handler") })
	client.roots = x509.NewCertPool()
	_, err := client.Status(t.Context(), base, token)
	require.Equal(t, "tls", ErrorCode(err))
	client.lookup = func(ctx context.Context, network, host string) ([]netip.Addr, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	_, err = client.Status(ctx, base, token)
	require.Equal(t, "timeout", ErrorCode(err))
}

func TestRedactedAndUnavailable(t *testing.T) {
	data := []byte(`{"success":true,"obj":{"panelVersion":"v3.13.0-hidden","uptime":0,"cpu":10,"mem":{"current":1,"total":0},"xray":{"version":"1.2.3-synthetic-credential","state":"private"},"unavailableMetrics":["cpu"]}}`)
	got, err := parseStatus(data, token, "/hidden")
	require.NoError(t, err)
	require.Equal(t, Snapshot{XrayState: "unknown", MemoryPercent: -1, CPUPercent: -1}, got)
}
