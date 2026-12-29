// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package lines

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestSnapshots(t *testing.T) {
	good := Item{Code: "A1", Name: "甲", Status: "ready", PanelID: uuid.NewString(), InboundID: 1}
	raw, err := Encode([]Item{good})
	require.NoError(t, err)
	items, err := Decode(raw)
	require.NoError(t, err)
	require.Equal(t, []Item{good}, items)
	for _, other := range []Item{
		{Code: "A1", Name: "乙", Status: "pending"},
		{Code: "B2", Name: "甲", Status: "pending"},
		{Code: "B2", Name: "乙", Status: "pending", PanelID: good.PanelID, InboundID: 1},
		{Code: "B2", Name: "乙", Status: "failed", InboundID: 1},
		{Code: "B2", Name: "乙", Status: "invalid"},
		{Code: "B2", Name: "乙\n甲", Status: "ready"},
		{Code: "DIRECT", Name: "乙", Status: "ready"},
	} {
		values := []Item{good, other}
		_, err = Encode(values)
		require.ErrorIs(t, err, ErrUnavailable)
		b, err := json.Marshal(values)
		require.NoError(t, err)
		_, err = Decode(string(b))
		require.ErrorIs(t, err, ErrUnavailable)
	}
	for _, raw := range []string{"", "[]", "null", "[{}]", "{}", "[", "[null]"} {
		_, err := Decode(raw)
		require.ErrorIs(t, err, ErrUnavailable)
	}
}
