// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"testing"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/internal/lines"
)

func TestProfileEscapesLabelsAndKeepsManualOrder(t *testing.T) {
	profile := demoProfile([]lines.Item{
		{Name: `甲", {type: auto}, #`, PanelID: "internal-panel", InboundID: 44229},
		{Name: "乙 · 🎐"},
	})
	require.YAMLEq(t, `mode: rule
proxies: []
proxy-groups:
  - name: PROXY
    type: select
    proxies: ['甲", {type: auto}, # · 模拟', '乙 · 🎐 · 模拟', DIRECT]
  - { name: '甲", {type: auto}, # · 模拟', type: select, proxies: [DIRECT] }
  - { name: '乙 · 🎐 · 模拟', type: select, proxies: [DIRECT] }
rules: ['MATCH,PROXY']
`, profile)
	require.NotContains(t, profile, "internal-panel")
	require.NotContains(t, profile, "44229")
}
