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
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/httpapi"
	"subkite.local/subscriptions/internal/testdb"
)

const settingsPath = "/api/admin/settings"

func settingsAdmin(t *testing.T, pool *db.DB) *browser {
	t.Helper()
	admin := setupBrowser(t, pool, httpapi.SetupConfig{})
	admin.request(t, "POST", "/api/setup", contract.SetupRequest{
		Email: "admin@example.test", Password: rand.Text(),
	}, 200)
	return admin
}

func settingsChange() contract.UpdateSettingsRequest {
	return contract.UpdateSettingsRequest{
		SiteName: "测试站点", LogoURL: new("/brand.svg"), RegistrationEnabled: new(false),
		Revision: 1, Reason: "更新站点配置",
		SMTP: contract.SMTPUpdate{
			Enabled: new(false), Host: new(""), Port: 587, TLSMode: contract.Starttls,
			Username: new(""), FromAddress: new(""),
		},
	}
}

// Reject extra fields as well as incorrect values. A regular typed decode
// would silently accept a leaked password or an entire private SMTP object.
func settingsResponse[T any](t *testing.T, data []byte) T {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var result T
	require.True(t, decoder.Decode(&result) == nil, "unexpected settings response fields")
	return result
}

func TestSettingsAccessAndRegistration(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		guest := newBrowser(t, userOrigin(t, pool))
		user := newBrowser(t, guest.origin)
		staff := supportBrowser(t, admin, guest.origin)
		existing := register(t, user)
		change := settingsChange()
		for _, tc := range []struct {
			b      *browser
			status int
		}{{newBrowser(t, admin.origin), 401}, {staff, 403}, {user, 404}} {
			tc.b.request(t, "GET", settingsPath, nil, tc.status)
			tc.b.request(t, "POST", settingsPath, change, tc.status)
		}
		defaults := fetch[contract.AdminSettings](t, admin, "GET", settingsPath, nil)
		require.Equal(t, contract.AdminSettings{
			SiteName: "SubKite", RegistrationEnabled: true, Revision: 1,
			SMTP: contract.SMTPSettings{Port: 587, TLSMode: contract.Starttls},
		}, defaults)
		require.Equal(t, contract.SiteSettings{SiteName: "SubKite", RegistrationEnabled: true},
			fetch[contract.SiteSettings](t, guest, "GET", "/api/site", nil))

		saved := fetch[contract.AdminSettings](t, admin, "POST", settingsPath, change)
		require.Equal(t, 2, saved.Revision)
		require.False(t, saved.RegistrationEnabled)
		// A fresh server must enforce the same policy as the one that saved it.
		fresh := newBrowser(t, userOrigin(t, pool))
		require.Equal(t, contract.SiteSettings{SiteName: change.SiteName, LogoURL: *change.LogoURL},
			fetch[contract.SiteSettings](t, fresh, "GET", "/api/site", nil))
		next := contract.Credentials{Email: "new@example.test", Password: rand.Text()}
		data := fresh.request(t, "POST", "/api/auth/register", next, 403)
		require.Equal(t, "registration_closed", settingsResponse[contract.Error](t, data).Code)
		require.Equal(t, existing.Email, fetch[contract.User](t, user, "GET", "/api/me", nil).Email)
		fresh.request(t, "POST", "/api/auth/login", existing, 200)

		change.Revision, change.RegistrationEnabled = saved.Revision, new(true)
		admin.request(t, "POST", settingsPath, change, 200)
		guest.request(t, "POST", "/api/auth/register", next, 200)
	})
}

func TestSettingsSMTPPrivacy(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		guest := newBrowser(t, userOrigin(t, pool))
		change := settingsChange()
		change.LogoURL = new("https://static.example.test/brand.svg")
		change.SMTP = contract.SMTPUpdate{
			Enabled: new(true), Host: new("mail.example.test"), Port: 465, TLSMode: contract.TLS,
			Username: new("mailer"), FromAddress: new("notify@example.test"), Password: new(rand.Text()),
		}
		secret, replacement := *change.SMTP.Password, rand.Text()
		save := func(hasPassword bool) {
			t.Helper()
			data := admin.request(t, "POST", settingsPath, change, 200)
			read := admin.request(t, "GET", settingsPath, nil, 200)
			for _, response := range [][]byte{data, read} {
				require.False(t, bytes.Contains(response, []byte(secret)) || bytes.Contains(response, []byte(replacement)))
			}
			got := settingsResponse[contract.AdminSettings](t, data)
			require.Equal(t, got, settingsResponse[contract.AdminSettings](t, read))
			require.Equal(t, change.Revision+1, got.Revision)
			require.Equal(t, contract.SMTPSettings{
				Enabled: true, Host: *change.SMTP.Host, Port: 465, TLSMode: contract.TLS,
				Username: *change.SMTP.Username, FromAddress: *change.SMTP.FromAddress, HasPassword: hasPassword,
			}, got.SMTP)
			change.Revision = got.Revision
		}
		save(true)
		var stored []byte
		require.NoError(t, pool.QueryRowContext(t.Context(), "SELECT smtp_password FROM site_settings WHERE id=1").Scan(&stored))
		require.False(t, bytes.Contains(stored, []byte(secret)))
		require.Greater(t, len(stored), len(secret))
		public := guest.request(t, "GET", "/api/site", nil, 200)
		require.Equal(t, contract.SiteSettings{SiteName: change.SiteName, LogoURL: *change.LogoURL},
			settingsResponse[contract.SiteSettings](t, public))

		change.SMTP.Password = new("")
		change.SiteName = "新站点名称"
		save(true)
		change.SMTP.Password = nil
		for _, edit := range []func(*contract.SMTPUpdate){
			func(s *contract.SMTPUpdate) { s.Host = new("other.example.test") },
			func(s *contract.SMTPUpdate) { s.Port = 587 },
			func(s *contract.SMTPUpdate) { s.TLSMode = contract.Starttls },
			func(s *contract.SMTPUpdate) { s.Username = new("other") },
		} {
			invalid := change
			edit(&invalid.SMTP)
			admin.request(t, "POST", settingsPath, invalid, 400)
		}
		change.SMTP.Host, change.SMTP.Password = new("other.example.test"), &replacement
		save(true)
		change.SMTP.Password, change.SMTP.ClearPassword, change.SMTP.Username = nil, new(true), new("")
		save(false)

		log := admin.request(t, "GET", "/api/admin/audit", nil, 200)
		require.False(t, bytes.Contains(log, []byte(secret)) || bytes.Contains(log, []byte(replacement)))
		count := 0
		for _, e := range settingsResponse[[]contract.AuditEntry](t, log) {
			if e.Action == "settings.updated" {
				count++
				require.Equal(t, "admin@example.test", e.Actor)
				require.Contains(t, e.Detail, change.Reason)
			}
		}
		require.Equal(t, 4, count)
	})
}

func TestSettingsValidation(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		before := fetch[contract.AdminSettings](t, admin, "GET", settingsPath, nil)
		for name, edit := range map[string]func(*contract.UpdateSettingsRequest){
			"empty name":     func(c *contract.UpdateSettingsRequest) { c.SiteName = "  " },
			"long name":      func(c *contract.UpdateSettingsRequest) { c.SiteName = strings.Repeat("站", 49) },
			"unsafe logo":    func(c *contract.UpdateSettingsRequest) { c.LogoURL = new("javascript:alert(1)") },
			"insecure logo":  func(c *contract.UpdateSettingsRequest) { c.LogoURL = new("http://cdn.example.test/a") },
			"network path":   func(c *contract.UpdateSettingsRequest) { c.LogoURL = new("//cdn.example.test/a") },
			"missing switch": func(c *contract.UpdateSettingsRequest) { c.RegistrationEnabled = nil },
			"missing reason": func(c *contract.UpdateSettingsRequest) { c.Reason = "  " },
			"bad port":       func(c *contract.UpdateSettingsRequest) { c.SMTP.Port = 65536 },
			"plaintext":      func(c *contract.UpdateSettingsRequest) { c.SMTP.TLSMode = "plain" },
			"missing host": func(c *contract.UpdateSettingsRequest) {
				c.SMTP.Enabled, c.SMTP.FromAddress = new(true), new("a@example.test")
			},
			"invalid sender": func(c *contract.UpdateSettingsRequest) {
				c.SMTP.Enabled, c.SMTP.Host, c.SMTP.FromAddress = new(true), new("mail.example.test"), new("invalid")
			},
			"ambiguous password": func(c *contract.UpdateSettingsRequest) {
				c.SMTP.Password, c.SMTP.ClearPassword = new(rand.Text()), new(true)
			},
		} {
			t.Run(name, func(t *testing.T) {
				change := settingsChange()
				edit(&change)
				admin.request(t, "POST", settingsPath, change, 400)
			})
		}
		require.Equal(t, before, fetch[contract.AdminSettings](t, admin, "GET", settingsPath, nil))
	})
}

func TestSettingsConcurrentSave(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		winners := make(chan string, 2)
		t.Run("same revision", func(t *testing.T) {
			for _, name := range []string{"Alpha", "Beta"} {
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					change := settingsChange()
					change.SiteName = name
					data := admin.request(t, "POST", settingsPath, change, 200, 409)
					var problem contract.Error
					require.NoError(t, json.Unmarshal(data, &problem))
					if problem.Code != "" {
						require.Equal(t, "settings_conflict", problem.Code)
						return
					}
					got := settingsResponse[contract.AdminSettings](t, data)
					require.Equal(t, name, got.SiteName)
					winners <- name
				})
			}
		})
		require.Len(t, winners, 1)
		got := fetch[contract.AdminSettings](t, admin, "GET", settingsPath, nil)
		require.Equal(t, <-winners, got.SiteName)
		require.Equal(t, 2, got.Revision)
		stale := admin.request(t, "POST", settingsPath, settingsChange(), 409)
		require.Equal(t, "settings_conflict", settingsResponse[contract.Error](t, stale).Code)
		require.Equal(t, got, fetch[contract.AdminSettings](t, admin, "GET", settingsPath, nil))
	})
}

func TestSettingsAuditFailureRollsBack(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		before := fetch[contract.AdminSettings](t, admin, "GET", settingsPath, nil)
		_, err := pool.ExecContext(t.Context(), "ALTER TABLE audit_log RENAME TO unavailable_audit_log")
		require.NoError(t, err)
		admin.request(t, "POST", settingsPath, settingsChange(), 500)
		require.Equal(t, before, fetch[contract.AdminSettings](t, admin, "GET", settingsPath, nil))
	})
}
