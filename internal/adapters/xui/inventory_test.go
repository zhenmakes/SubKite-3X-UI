// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package xui

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	nodePath    = "/hidden/panel/api/nodes/list"
	inboundPath = "/hidden/panel/api/inbounds/list"
	emptyList   = `{"success":true,"obj":[]}`
	oneNode     = `{"success":true,"obj":[{"id":1,"enable":true}]}`
)

func TestInventory(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	var calls atomic.Int32
	c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Host != "example.com:8443" || r.TLS.ServerName != "example.com" ||
			r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("Accept") != "application/json" {
			t.Error("unexpected inventory request")
			return
		}
		switch calls.Add(1) {
		case 1:
			if r.URL.RequestURI() != nodePath {
				t.Error("expected node list")
			}
			fmt.Fprint(w, `{"success":true,"msg":"private","obj":[
				{"id":1,"name":"edge-1","enable":true,"status":"online","guid":"node-guid","key":"private","address":"192.0.2.1"},
				{"id":2,"name":" 华东 2 ","enable":false,"status":"offline"},
				{"id":3,"name":"synthetic-credential","enable":true,"status":"private"}
			]}`)
		case 2:
			if r.URL.RequestURI() != inboundPath {
				t.Error("expected inbound list")
			}
			fmt.Fprint(w, `{"success":true,"obj":[
				{"id":1,"nodeId":null,"originNodeGuid":"","enable":true,"remark":"VLESS-443","protocol":"vless","port":443,
				 "settings":"private","streamSettings":"private","clientStats":[{"email":"demo@example.org"}]},
				{"id":2,"nodeId":0,"enable":false,"remark":"192.0.2.1","protocol":"trojan","port":8443},
				{"id":3,"nodeId":2,"originNodeGuid":"node-guid","enable":true,"remark":"hiDDen 1","protocol":"vmess","port":1},
				{"id":4,"nodeId":99,"enable":true,"remark":"海外_4","protocol":"shadowsocks","port":65535},
				{"id":5,"originNodeGuid":"private","enable":true,"protocol":"private","port":8080},
				{"id":6,"nodeId":0,"originNodeGuid":"private","enable":true,"protocol":"wireguard","port":8443}
			]}`)
		default:
			t.Error("unexpected extra request")
		}
	})
	got, err := c.Inventory(t.Context(), base, token)
	require.NoError(t, err)
	require.EqualValues(t, 2, calls.Load())
	require.Equal(t, Inventory{
		Nodes: []Node{
			{ID: 1, Name: "edge-1", Enabled: true, Status: "online"},
			{ID: 2, Name: "华东 2", Enabled: false, Status: "offline"},
			{ID: 3, Enabled: true, Status: "unknown"},
		},
		Inbounds: []Inbound{
			{ID: 1, Remark: "VLESS-443", Protocol: "vless", Port: 443, Enabled: true},
			{ID: 2, Protocol: "trojan", Port: 8443},
			{ID: 3, NodeID: 2, Protocol: "vmess", Port: 1, Enabled: true},
			{ID: 4, NodeID: 99, Remark: "海外_4", Protocol: "shadowsocks", Port: 65535, Enabled: true},
			{ID: 5, NodeID: -1, Protocol: "unknown", Port: 8080, Enabled: true},
			{ID: 6, NodeID: -1, Protocol: "wireguard", Port: 8443, Enabled: true},
		},
	}, got)
}

func TestInventoryLabels(t *testing.T) {
	p := panel{path: "/ops/Hidden", token: "test-xui-access-abc"}
	for _, s := range []string{
		"192.0.2.1", "[2001:db8::1]", "user@example.org", "demo.example.org", "/sub/abc", "hidden", "OPS-1",
		"TEST-XUI-ACCESS-ABC", "Bearer abc", "API_KEY abc", "密码 123", "0123456789abcdef", "a\nb", "\tlabel",
		"node\u202Ename", "<tag>", strings.Repeat("中", 33),
	} {
		require.Empty(t, p.shortLabel(s))
	}
	require.Equal(t, strings.Repeat("中", 32), p.shortLabel(strings.Repeat("中", 32)))
}

func TestEmptyInventory(t *testing.T) {
	c := localClient(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, emptyList) })
	got, err := c.Inventory(t.Context(), base, token)
	require.NoError(t, err)
	require.Equal(t, Inventory{Nodes: []Node{}, Inbounds: []Inbound{}}, got)
}

func TestInventoryFailureIsAtomic(t *testing.T) {
	for _, tc := range []struct {
		name, endpoint string
		status         int
		body           string
		code           failure
	}{
		{"node permissions", nodePath, 403, token, denied},
		{"missing node array", nodePath, 200, `{"success":true}`, invalid},
		{"node null", nodePath, 200, `{"success":true,"obj":null}`, invalid},
		{"duplicate node", nodePath, 200, `{"success":true,"obj":[{"id":1,"enable":true},{"id":1,"enable":false}]}`, invalid},
		{"invalid node", nodePath, 200, `{"success":true,"obj":[{"id":0,"enable":true}]}`, invalid},
		{"missing flag", nodePath, 200, `{"success":true,"obj":[{"id":1}]}`, invalid},
		{"node size", nodePath, 200, oneNode + strings.Repeat(" ", maxBody), invalid},
		{"inbound permissions", inboundPath, 401, token, denied},
		{"inbound redirect", inboundPath, 302, token, invalid},
		{"inbound failure", inboundPath, 200, `{"success":false,"msg":"private","obj":[]}`, invalid},
		{"inbound object", inboundPath, 200, `{"success":true,"obj":{}}`, invalid},
		{"trailing data", inboundPath, 200, emptyList + "{}", invalid},
		{"inbound size", inboundPath, 200, emptyList + strings.Repeat(" ", maxInboundBody), invalid},
		{"duplicate inbound", inboundPath, 200, `{"success":true,"obj":[
			{"id":1,"port":443,"protocol":"vless","enable":true},
			{"id":1,"nodeId":1,"port":443,"protocol":"vmess","enable":true}]}`, invalid},
		{"invalid reference", inboundPath, 200, `{"success":true,"obj":[{"id":1,"nodeId":-1,"port":443,"protocol":"vless","enable":true}]}`, invalid},
		{"large ID", inboundPath, 200, `{"success":true,"obj":[{"id":2147483648,"port":443,"protocol":"vless","enable":true}]}`, invalid},
		{"invalid port", inboundPath, 200, `{"success":true,"obj":[{"id":1,"port":65536,"protocol":"vless","enable":true}]}`, invalid},
		{"null flag", inboundPath, 200, `{"success":true,"obj":[{"id":1,"port":443,"protocol":"vless","enable":null}]}`, invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == nodePath && tc.endpoint == inboundPath {
					fmt.Fprint(w, oneNode)
					return
				}
				if r.URL.Path != tc.endpoint {
					t.Error("unexpected extra request")
				}
				if tc.status == 302 {
					w.Header().Set("Location", "/other")
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			})
			got, err := c.Inventory(t.Context(), base, token)
			require.Equal(t, Inventory{}, got)
			require.EqualError(t, err, string(tc.code))
			require.Equal(t, string(tc.code), ErrorCode(err))
		})
	}
}

func TestInventoryRecordLimits(t *testing.T) {
	for _, excess := range []string{"", nodePath, inboundPath} {
		c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
			n, fields := maxNodes, ""
			if r.URL.Path == inboundPath {
				n, fields = maxInbounds, `,"port":443,"protocol":"vless"`
			}
			if r.URL.Path == excess {
				n++
			}
			fmt.Fprint(w, `{"success":true,"obj":[`)
			for i := 1; i <= n; i++ {
				if i > 1 {
					fmt.Fprint(w, ",")
				}
				fmt.Fprintf(w, `{"id":%d,"enable":true%s}`, i, fields)
			}
			fmt.Fprint(w, "]}")
		})
		got, err := c.Inventory(t.Context(), base, token)
		if excess == "" {
			require.NoError(t, err)
			require.Len(t, got.Nodes, maxNodes)
			require.Len(t, got.Inbounds, maxInbounds)
		} else {
			require.ErrorIs(t, err, invalid)
			require.Equal(t, Inventory{}, got)
		}
	}
}

func TestInventoryRejectsInvalidConfiguration(t *testing.T) {
	c := Client{lookup: func(context.Context, string, string) ([]netip.Addr, error) {
		t.Error("invalid inputs must be rejected before DNS")
		return nil, blocked
	}}
	got, err := c.Inventory(t.Context(), base, "short")
	require.ErrorIs(t, err, invalid)
	require.Equal(t, Inventory{}, got)
	got, err = c.Inventory(t.Context(), "http://example.com", token)
	require.ErrorIs(t, err, blocked)
	require.Equal(t, Inventory{}, got)
}

func TestInventoryRechecksDNS(t *testing.T) {
	for _, code := range []failure{blocked, timeout} {
		t.Run(string(code), func(t *testing.T) {
			c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != nodePath {
					t.Error("must reject second lookup before dialing")
				}
				fmt.Fprint(w, oneNode)
			})
			var lookups atomic.Int32
			lookup := c.lookup
			c.lookup = func(ctx context.Context, network, host string) ([]netip.Addr, error) {
				if lookups.Add(1) == 1 {
					return lookup(ctx, network, host)
				}
				if code == timeout {
					return nil, context.DeadlineExceeded
				}
				return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
			}
			got, err := c.Inventory(t.Context(), base, token)
			require.Equal(t, Inventory{}, got)
			require.ErrorIs(t, err, code)
			require.EqualValues(t, 2, lookups.Load())
		})
	}
}
