// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/auth"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/httpapi"
	"subkite.local/subscriptions/internal/store"
	"subkite.local/subscriptions/internal/testdb"
)

const panelsPath = "/api/admin/panels"

func panelInput() contract.PanelInput {
	return contract.PanelInput{Name: "Test panel", BaseURL: new("https://Panel.example.test:443/private-prefix/"),
		Token: new(rand.Text()), Enabled: new(true), Revision: new(0), Reason: "测试配置"}
}

func TestPanelsLifecycle(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		b := settingsAdmin(t, pool)
		guest := newBrowser(t, b.origin)
		support := supportBrowser(t, b, userOrigin(t, pool))
		in := panelInput()
		token := *in.Token
		checkPrivate := func(data []byte) {
			t.Helper()
			for _, secret := range []string{"private-prefix", token, "credentials", "baseUrl", `"token"`} {
				require.False(t, bytes.Contains(data, []byte(secret)), "private value appeared in response")
			}
		}
		require.Empty(t, fetch[[]contract.Panel](t, b, "GET", panelsPath, nil))
		data := b.request(t, "POST", panelsPath, in, 200)
		checkPrivate(data)
		var p contract.Panel
		require.NoError(t, json.Unmarshal(data, &p))
		require.True(t, p.Enabled && p.HasBasePath)
		require.Equal(t, "https://panel.example.test", p.Origin)
		require.Equal(t, contract.PanelUnchecked, p.CheckStatus)
		require.Equal(t, 1, p.Revision)
		path := panelsPath + "/" + p.ID
		for _, tc := range []struct {
			browser *browser
			code    int
		}{{guest, 401}, {support, 403}} {
			tc.browser.request(t, "GET", panelsPath, nil, tc.code)
			for _, url := range []string{panelsPath, path, path + "/check", path + "/remove"} {
				tc.browser.request(t, "POST", url, in, tc.code)
			}
		}
		q := store.New(pool)
		original, err := q.GetPanel(t.Context(), p.ID)
		require.NoError(t, err)
		checkPrivate(original.Credentials)
		require.NotEmpty(t, original.Credentials)
		checkPrivate(b.request(t, "GET", panelsPath, nil, 200))
		b.request(t, "POST", panelsPath, in, 409)
		in.Name = "Secondary"
		second := fetch[contract.Panel](t, b, "POST", panelsPath, in)
		change := contract.PanelInput{Name: "Secondary", Enabled: new(false), Revision: new(1), Reason: "本地停用"}
		b.request(t, "POST", path, change, 409)
		change.Name = "Test panel 2"
		disabled := fetch[contract.Panel](t, b, "POST", path, change)
		require.False(t, disabled.Enabled)
		require.Equal(t, 2, disabled.Revision)
		after, err := q.GetPanel(t.Context(), p.ID)
		require.NoError(t, err)
		require.True(t, bytes.Equal(original.Credentials, after.Credentials))
		b.request(t, "POST", path+"/check", contract.PanelCheck{Revision: 2}, 409)
		b.request(t, "POST", path, change, 409)
		change.Revision = new(2)
		change.BaseURL = new("https://changed.example.test")
		b.request(t, "POST", path, change, 400)
		change.BaseURL = nil
		change.Token = new(rand.Text())
		checkPrivate(b.request(t, "POST", path, change, 200))
		after, err = q.GetPanel(t.Context(), p.ID)
		require.NoError(t, err)
		require.False(t, bytes.Equal(original.Credentials, after.Credentials))
		b.request(t, "POST", path+"/remove", contract.PanelRemoval{Revision: 2, Reason: "移除配置"}, 409)
		b.request(t, "POST", path+"/remove", contract.PanelRemoval{Revision: 3, Reason: "移除配置"}, 200)
		list := fetch[[]contract.Panel](t, b, "GET", panelsPath, nil)
		require.Equal(t, []contract.Panel{second}, list)
		log := b.request(t, "GET", "/api/admin/audit", nil, 200)
		checkPrivate(log)
		for _, action := range []string{"panel.created", "panel.updated", "panel.removed"} {
			require.True(t, bytes.Contains(log, []byte(action)))
		}
	})
}

func TestPanelsValidation(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		b := settingsAdmin(t, pool)
		for _, edit := range []func(*contract.PanelInput){
			func(in *contract.PanelInput) { in.Name = strings.Repeat("名", 49) },
			func(in *contract.PanelInput) { in.Enabled = nil },
			func(in *contract.PanelInput) { in.BaseURL = nil },
			func(in *contract.PanelInput) { in.BaseURL = new("http://panel.example.test") },
			func(in *contract.PanelInput) { in.BaseURL = new("https://127.0.0.1:1234/") },
			func(in *contract.PanelInput) { in.BaseURL = new("https://panel.example.test/panel/api/") },
			func(in *contract.PanelInput) { in.Reason = " " },
			func(in *contract.PanelInput) { in.Reason = "key: " + *in.Token },
			func(in *contract.PanelInput) { in.Revision = new(-1) },
			func(in *contract.PanelInput) { in.Token = nil },
			func(in *contract.PanelInput) { in.Token = new("bad\n" + rand.Text()) },
		} {
			in := panelInput()
			edit(&in)
			b.request(t, "POST", panelsPath, in, 400)
		}
		_, err := pool.ExecContext(t.Context(), "ALTER TABLE audit_log RENAME TO unavailable_audit_log")
		require.NoError(t, err)
		b.request(t, "POST", panelsPath, panelInput(), 500)
		require.Empty(t, fetch[[]contract.Panel](t, b, "GET", panelsPath, nil))
	})
}

func TestPanelsLostKey(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		b := setupBrowser(t, pool, httpapi.SetupConfig{})
		creds := contract.Credentials{Email: "qa@example.test", Password: rand.Text()}
		b.request(t, "POST", "/api/setup", creds, 200)
		p := fetch[contract.Panel](t, b, "POST", panelsPath, panelInput())
		other := make([]byte, 32)
		rand.Read(other)
		srv := httptest.NewServer(httpapi.NewAdmin(pool, auth.NewStaff(pool, false), nil, other))
		defer srv.Close()
		restarted := newBrowser(t, srv.URL)
		restarted.request(t, "POST", "/api/auth/login", creds, 200)
		path := panelsPath + "/" + p.ID
		result := fetch[contract.Panel](t, restarted, "POST", path+"/check", contract.PanelCheck{Revision: p.Revision})
		require.Equal(t, contract.PanelKeyError, result.CheckStatus)
		require.Nil(t, result.Snapshot)
		input := panelInput()
		input.Revision = &result.Revision
		input.BaseURL = nil
		restarted.request(t, "POST", path, input, 409)
		input.BaseURL = new("https://example.test")
		fixed := fetch[contract.Panel](t, restarted, "POST", path, input)
		require.False(t, fixed.HasBasePath)
		require.Equal(t, contract.PanelUnchecked, fixed.CheckStatus)
	})
}
