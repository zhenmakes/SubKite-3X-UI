// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package billing

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPriceList(t *testing.T) {
	terms := []Period{{12, "99999999"}, {3, "250"}, {1, "1"}, {6, "400"}}
	raw, err := Encode(terms)
	require.NoError(t, err)
	require.Equal(t, []Period{{1, "1"}, {3, "250"}, {6, "400"}, {12, "99999999"}}, terms)
	decoded, err := Decode(raw)
	require.NoError(t, err)
	require.Equal(t, terms, decoded)
	for months, want := range map[int]int64{1: 1, 3: 250, 6: 400, 12: 99999999} {
		amount, ok := Price(raw, months)
		require.True(t, ok)
		require.Equal(t, want, amount)
	}
	_, ok := Price(raw, 2)
	require.False(t, ok)
	fixed, err := Encode(nil)
	require.NoError(t, err)
	require.Equal(t, "[]", fixed)
	_, ok = Price(fixed, 1)
	require.False(t, ok)
}

func TestRejectInvalidPrices(t *testing.T) {
	for _, value := range []string{"", " ", "0", "+1", "-1", "01", "1.00", "1e3", "100000000", "9223372036854775808"} {
		_, err := Encode([]Period{{1, value}})
		require.Error(t, err)
	}
	for _, raw := range []string{
		"", "null", "{}", "[",
		`[{"months":1,"priceMinor":"10"},{"months":1,"priceMinor":"20"}]`,
		`[{"months":1,"priceMinor":"10"},{"months":2,"priceMinor":"20"}]`,
		`[{"months":1,"priceMinor":"10"},{"months":3,"priceMinor":"0"}]`,
	} {
		amount, ok := Price(raw, 1)
		require.False(t, ok)
		require.Zero(t, amount)
	}
}
