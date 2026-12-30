// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package profile

import (
	"bytes"
	"encoding/base64"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"subkite.local/subscriptions/internal/lines"
)

func exampleLink(id, server, query string) string {
	return "vless://" + id + "@" + server + "?" + query + "#panel-private-label"
}

func TestRenderMihomo(t *testing.T) {
	key := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{42}, 32))
	id := uuid.NewString()
	links := []string{
		exampleLink(id, "edge.example.test:443", "type=raw&security=tls&encryption=none&headerType=none&flow=xtls-rprx-vision&sni=tls.example.test&alpn=h2%2Chttp%2F1.1&fp=chrome&allowInsecure=0"),
		exampleLink(id, "[2001:db8::1]:8888", "type=ws&security=none&path=%2Ftest%3Fed%3D1024&host=ws.example.test%3A8888"),
		exampleLink(id, "192.0.2.2:8443", "type=grpc&serviceName=service.Test&mode=gun&authority=&security=tls&insecure=false&packetEncoding=xudp"),
		exampleLink(id, "edge.example.test:443", "type=tcp&security=reality&pbk="+key+"&sid=01af&spx=%2Fprobe&sni=edge.example.test&support-x25519mlkem768=true"),
	}
	names := []string{"线路 : [\"a\", #b]", "true", "C + & D", "末项"}
	got, err := Render(links, names, "")
	require.NoError(t, err)
	explicit, err := Render(links, names, "mihomo")
	require.NoError(t, err)
	require.True(t, bytes.Equal(got, explicit))
	require.False(t, bytes.Contains(got, []byte("panel-private-label")))

	var config struct {
		Mode    string
		Proxies []map[string]any
		Groups  []struct {
			Name, Type string
			Proxies    []string
		} `yaml:"proxy-groups"`
		Rules []string
	}
	require.NoError(t, yaml.Unmarshal(got, &config))
	require.Equal(t, "rule", config.Mode)
	require.Equal(t, []string{"MATCH,PROXY"}, config.Rules)
	require.Len(t, config.Groups, 1)
	require.Equal(t, "PROXY", config.Groups[0].Name)
	require.Equal(t, "select", config.Groups[0].Type)
	require.Equal(t, names, config.Groups[0].Proxies)
	require.Len(t, config.Proxies, len(names))
	for i, proxy := range config.Proxies {
		require.Equal(t, names[i], proxy["name"])
		require.Equal(t, "vless", proxy["type"])
		require.Equal(t, true, proxy["udp"])
		require.True(t, proxy["uuid"] == id)
		require.NotEqual(t, true, proxy["skip-cert-verify"])
	}
	tcp, ws, grpc, reality := config.Proxies[0], config.Proxies[1], config.Proxies[2], config.Proxies[3]
	require.Equal(t, "tcp", tcp["network"])
	require.Equal(t, true, tcp["tls"])
	require.Equal(t, "tls.example.test", tcp["servername"])
	require.Equal(t, "chrome", tcp["client-fingerprint"])
	require.Equal(t, []any{"h2", "http/1.1"}, tcp["alpn"])
	require.Equal(t, "xtls-rprx-vision", tcp["flow"])
	require.Equal(t, "ws", ws["network"])
	require.Equal(t, "2001:db8::1", ws["server"])
	require.Equal(t, 8888, ws["port"])
	require.Equal(t, false, ws["tls"])
	require.Equal(t, map[string]any{"path": "/test?ed=1024", "headers": map[string]any{"Host": "ws.example.test:8888"}}, ws["ws-opts"])
	require.Equal(t, "grpc", grpc["network"])
	require.Equal(t, map[string]any{"grpc-service-name": "service.Test"}, grpc["grpc-opts"])
	require.Equal(t, "xudp", grpc["packet-encoding"])
	require.Equal(t, true, reality["tls"])
	require.Equal(t, map[string]any{"public-key": key, "short-id": "01af", "support-x25519mlkem768": true}, reality["reality-opts"])
	require.False(t, bytes.Contains(got, []byte("/probe")))
}

func TestRenderBase64(t *testing.T) {
	id := uuid.NewString()
	links := []string{
		exampleLink(id, "[2001:db8::1]:443", "type=ws&security=tls&path=%2Fpath%3Fx%3D1%26y%3D2"),
		exampleLink(id, "edge.example.test:8000", "encryption=none"),
	}
	names := []string{"线路 #1? + /%", "第二条"}
	got, err := Render(links, names, "base64")
	require.NoError(t, err)
	raw, err := base64.StdEncoding.Strict().DecodeString(string(got))
	require.NoError(t, err)
	require.False(t, bytes.Contains(raw, []byte("panel-private-label")))
	rows := strings.Split(string(raw), "\n")
	require.Len(t, rows, len(names))
	for i, row := range rows {
		u, err := url.Parse(row)
		require.True(t, err == nil)
		require.Equal(t, "vless", u.Scheme)
		require.True(t, u.User.Username() == id)
		require.Equal(t, names[i], u.Fragment)
		before, err := url.Parse(links[i])
		require.True(t, err == nil)
		require.Equal(t, before.Host, u.Host)
		require.Equal(t, before.Query(), u.Query())
	}
}

func TestRenderRejectsInvalidOrUnsupportedLinksWithoutPartialOutput(t *testing.T) {
	id := uuid.NewString()
	server := "edge.example.test:443"
	valid := exampleLink(id, server, "type=tcp")
	invalid := []string{
		exampleLink(uuid.NewString(), server, "type=tcp"),
		"https" + strings.TrimPrefix(valid, "vless"), valid + "\n", valid + "%0a",
		exampleLink(id+":private", server, ""), exampleLink("", server, ""),
		exampleLink(uuid.Nil.String(), server, ""), exampleLink("not-a-uuid", server, ""),
		exampleLink(id, server+"/other", ""), exampleLink(id, "bad..test:443", ""),
		exampleLink(id, ":443", ""), exampleLink(id, "host.test", ""),
		exampleLink(id, "host.test:0", ""), exampleLink(id, "host.test:65536", ""),
		exampleLink(id, "[fe80::1%25eth0]:443", ""), exampleLink(id, "host.test:private", ""),
	}
	for _, query := range []string{
		"security=tls&security=none", "security=", "security=unknown", "security=none&flow=xtls-rprx-vision",
		"security=tls&allowInsecure=1", "security=tls&insecure=true", "security=tls&allowInsecure=", "security=tls&fp=unknown",
		"security=tls&sni=bad%20name", "security=tls&alpn=h2%2Cunknown", "security=tls&sid=ff",
		"security=reality&sni=edge.example.test&pbk=bad", "security=reality&sid=a",
		"type=kcp", "type=grpc&mode=multi", "type=grpc&authority=other.test", "type=grpc&serviceName=bad%0a",
		"type=ws&security=tls&flow=xtls-rprx-vision", "type=ws&host=a%0d%0aX-Test%3A1",
		"type=ws&path=%2F%250A", "type=ws&path=https://other.test", "type=ws&path=%ff",
		"type=ws&path=%", "type=ws&path=/&%70ath=/other", "type=ws&path=/" + strings.Repeat("x", maxLinkBytes),
		"headerType=http", "encryption=custom", "packetEncoding=invalid", "unknown=private", "unknown=",
	} {
		invalid = append(invalid, exampleLink(id, server, query))
	}
	for _, format := range []string{"mihomo", "base64"} {
		for i, raw := range invalid {
			got, err := Render([]string{valid, raw}, []string{"A", "B"}, format)
			require.Truef(t, err == errInvalid && got == nil, "%s case %d", format, i)
		}
	}
}

func TestRenderRequiresConsistentNamesAndFormat(t *testing.T) {
	link := exampleLink(uuid.NewString(), "edge.example.test:8443", "security=none")
	for _, tc := range []struct {
		count  int
		names  []string
		format string
	}{
		{0, nil, ""}, {1, nil, ""}, {1, []string{"A", "B"}, ""},
		{2, []string{"A", "A"}, "mihomo"}, {1, []string{"PROXY"}, ""},
		{1, []string{"DIRECT"}, ""}, {1, []string{"bad\nname"}, "base64"},
		{1, []string{"A"}, "other"}, {lines.Max + 1, make([]string, lines.Max+1), ""},
	} {
		links := make([]string, tc.count)
		for i := range links {
			links[i] = link
		}
		got, err := Render(links, tc.names, tc.format)
		require.True(t, err == errInvalid && got == nil)
	}
}
