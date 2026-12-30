// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"crypto/rand"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/testdb"
)

func TestOrderingPauseAndResume(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		// A typed bool alone cannot distinguish false from a missing field.
		checkFlag := func(data []byte, paused bool) {
			t.Helper()
			var state struct {
				Paused *bool `json:"orderingPaused"`
			}
			require.NoError(t, json.Unmarshal(data, &state))
			require.NotNil(t, state.Paused)
			require.Equal(t, paused, *state.Paused)
		}
		checkSettings := func(paused bool) contract.AdminSettings {
			t.Helper()
			public := f.guest.request(t, "GET", "/api/site", nil, 200)
			checkFlag(public, paused)
			site := settingsResponse[contract.SiteSettings](t, public)
			require.True(t, site.RegistrationEnabled)
			private := f.admin.request(t, "GET", settingsPath, nil, 200)
			checkFlag(private, paused)
			return settingsResponse[contract.AdminSettings](t, private)
		}
		initial := checkSettings(false)
		change := settingsChange()
		change.Revision, change.RegistrationEnabled, change.OrderingPaused = initial.Revision, new(true), new(true)
		applicant := newBrowser(t, f.owner.origin)
		creds := register(t, applicant)
		id := fetch[contract.User](t, applicant, "GET", "/api/me", nil).ID
		f.admin.request(t, "POST", "/api/admin/users/"+id+"/support", supportChange(true, 1, "客服排班"), 200)
		support := supportLogin(t, f.admin.origin, creds, id, "support")
		newBrowser(t, f.admin.origin).request(t, "POST", settingsPath, change, 401)
		f.owner.request(t, "POST", settingsPath, change, 404)
		support.request(t, "POST", settingsPath, change, 403)
		require.Equal(t, initial, checkSettings(false))

		purchase := contract.Purchase{PlanID: "duo", Kind: "purchase", RequestID: rand.Text()}
		pending := fetch[contract.Order](t, f.owner, "POST", "/api/orders", purchase)
		cancel := f.purchase(t)
		save := func(input any, paused bool) int {
			t.Helper()
			data := f.admin.request(t, "POST", settingsPath, input, 200)
			checkFlag(data, paused)
			saved := settingsResponse[contract.AdminSettings](t, data)
			require.Equal(t, saved, checkSettings(paused))
			return saved.Revision
		}
		revision := save(change, true)
		require.Equal(t, initial.Revision+1, revision)
		change.OrderingPaused = new(false)
		stale := f.admin.request(t, "POST", settingsPath, change, 409)
		require.Equal(t, "settings_conflict", settingsResponse[contract.Error](t, stale).Code)

		// Older clients omit the switch. Explicit null has the same meaning.
		legacy := map[string]any{
			"revision": revision, "reason": "更新站点名称", "siteName": "旧客户端",
			"logoUrl": change.LogoURL, "registrationEnabled": true, "smtp": change.SMTP,
		}
		legacy["revision"] = save(legacy, true)
		legacy["orderingPaused"] = nil
		change.Revision = save(legacy, true)

		next := purchase
		next.RequestID = rand.Text()
		denied := f.owner.request(t, "POST", "/api/orders", next, 409)
		require.Equal(t, "ordering_paused", settingsResponse[contract.Error](t, denied).Code)
		require.Equal(t, pending, fetch[contract.Order](t, f.owner, "POST", "/api/orders", purchase))
		grantAndWait(t, f.admin, f.owner, pending)
		cancelled := fetch[contract.Order](t, f.owner, "POST", "/api/orders/"+cancel.ID+"/cancel", nil)
		require.Equal(t, "cancelled", cancelled.Status)
		require.Len(t, fetch[[]contract.Order](t, f.owner, "GET", "/api/orders", nil), 2)
		checkSettings(true)

		save(change, false)
		created := fetch[contract.Order](t, f.owner, "POST", "/api/orders", next)
		require.Equal(t, "pending", created.Status)
		require.NotEqual(t, pending.ID, created.ID)
		require.Len(t, fetch[[]contract.Order](t, f.owner, "GET", "/api/orders", nil), 3)
	})
}
