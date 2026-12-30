// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package xui

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestClientLinks(t *testing.T) {
	want := testTarget()
	prefix := "vless://" + want.UUID + "@"
	first := prefix + "one.example.org:443?encryption=none&type=tcp"
	second := prefix + "two.example.org:443?type=ws&path=%2Fsocket#edge"
	list := func(links ...string) exchange {
		return exchange{route: "links/" + want.Email, reply: jsonString(map[string]any{"success": true, "obj": links})}
	}
	c := clientFixture(t, lookup(want), list(first, second))
	got, err := c.ClientLinks(t.Context(), base, token, want)
	require.NoError(t, err)
	require.True(t, slices.Equal(got, []string{first, second}))
	for name, links := range map[string][]string{
		"empty": {}, "missing": {first}, "extra": {first, second, prefix + "three.example.org:8443"},
		"duplicate": {first, first}, "duplicate endpoint": {first, prefix + "ONE.example.org:443#another"},
		"empty link": {first, ""}, "wrong credential": {first, strings.Replace(second, want.UUID, "other", 1)},
		"unsupported":      {first, strings.Replace(second, "vless", "vmess", 1)},
		"malformed":        {first, prefix + "host.example.org:65536"},
		"invalid host":     {first, prefix + "not a host:443"},
		"invalid port":     {first, prefix + "host.example.org"},
		"missing host":     {first, prefix + ":443"},
		"embedded control": {first, second + "%0d%0a"},
		"credential echo":  {first, second + token},
		"base path echo":   {first, second + "%68idden"},
		"sub ID echo":      {first, second + want.SubID},
		"loopback":         {first, prefix + "[::1]:443"},
		"extra user":       {first, prefix + "other@two.example.org:443"},
		"password":         {first, "vless://" + want.UUID + ":pass@two.example.org:443"},
	} {
		t.Run(name, func(t *testing.T) {
			c := clientFixture(t, lookup(want), list(links...))
			got, err := c.ClientLinks(t.Context(), base, token, want)
			require.EqualError(t, err, "invalid")
			require.True(t, got == nil)
		})
	}
}

func TestClientLinksRequireCurrentGrant(t *testing.T) {
	want := testTarget()
	for key, value := range map[string]any{
		"usedTraffic": want.Quota, "enable": false, "inboundIds": []int{7}, "uuid": "other", "totalGB": want.Quota + 1,
	} {
		c := clientFixture(t, detailWith(want, key, value))
		got, err := c.ClientLinks(t.Context(), base, token, want)
		require.EqualError(t, err, "invalid")
		require.True(t, got == nil)
	}
	c := clientFixture(t)
	want.Enabled = false
	_, err := c.ClientLinks(t.Context(), base, token, want)
	require.EqualError(t, err, "invalid")
}
