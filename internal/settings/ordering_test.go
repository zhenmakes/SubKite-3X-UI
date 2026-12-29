// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package settings

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/store"
)

func TestOrderingPreference(t *testing.T) {
	for _, tc := range []struct {
		body         string
		paused, want bool
	}{
		{`{}`, false, false},
		{`{}`, true, true},
		{`{"orderingPaused":null}`, true, true},
		{`{"orderingPaused":true}`, false, true},
		{`{"orderingPaused":false}`, true, false},
	} {
		old := store.SiteSetting{Revision: 3, OrderingPaused: tc.paused}
		body := contract.UpdateSettingsRequest{
			SiteName: "Example", LogoURL: new(""), RegistrationEnabled: new(false), Revision: 3,
			SMTP: contract.SMTPUpdate{Enabled: new(false), Host: new(""), Port: 587, TLSMode: contract.Starttls,
				Username: new(""), FromAddress: new("")},
		}
		require.NoError(t, json.Unmarshal([]byte(tc.body), &body))
		got, err := Prepare(body, old, nil)
		require.NoError(t, err)
		require.Equal(t, tc.want, got.OrderingPaused, tc.body)
		body.Revision--
		_, err = Prepare(body, old, nil)
		require.ErrorIs(t, err, ErrConflict)
	}
}
