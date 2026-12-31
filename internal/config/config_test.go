// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package config

import (
	"encoding/hex"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

type env map[string]string

func (e env) get(key string) string { return e[key] }

func TestDefaults(t *testing.T) {
	c, err := Load(env{}.get)
	require.NoError(t, err)
	require.Equal(t, "sqlite", c.Driver)
	require.Equal(t, "subkite.db", c.DatabaseURL)
	require.Equal(t, "http://localhost:8080", c.PublicURL)
	require.False(t, c.LocalProxy)
	require.False(t, c.Secure)
	require.Nil(t, c.Secret)
	require.Empty(t, c.SetupToken)
}

func TestSiteSettings(t *testing.T) {
	values := env{
		"APP_PORT": "9090", "ADMIN_PORT": "9091", "TZ": "Asia/Shanghai", "SQLITE_PATH": "/data/custom.db",
		"APP_SECRET": strings.Repeat("ab", 32), "SETUP_TOKEN": strings.Repeat("t", 16),
		"SUBKITE_LOCAL_PROXY": "true", "SUBKITE_ADDR": ":18090",
	}
	c, err := Load(values.get)
	require.NoError(t, err)
	require.Equal(t, "/data/custom.db", c.DatabaseURL)
	require.Equal(t, "http://localhost:9090", c.PublicURL)
	require.True(t, c.LocalProxy)
	require.Equal(t, ":18090", c.Addr)
	require.Len(t, c.Secret, 32)
	require.Equal(t, values["SETUP_TOKEN"], c.SetupToken)

	values["APP_URL"] = "https://demo.example.org:8443/"
	c, err = Load(values.get)
	require.NoError(t, err)
	require.Equal(t, "https://demo.example.org:8443", c.PublicURL)
	require.True(t, c.Secure)
}

func TestPostgresSettings(t *testing.T) {
	values := env{"DB_DRIVER": "postgres", "DB_PASSWORD": "with spaces:$#@+/?%"}
	c, err := Load(values.get)
	require.NoError(t, err)
	require.Equal(t, "postgres", c.Driver)
	require.True(t, strings.HasSuffix(c.DatabaseURL, "sslmode=disable"))
	cfg, err := pgx.ParseConfig(c.DatabaseURL)
	require.NoError(t, err)
	require.Equal(t, "postgres", cfg.Host)
	require.Equal(t, "subkite", cfg.Database)
	require.Equal(t, "subkite", cfg.User)
	require.Equal(t, uint16(5432), cfg.Port)
	require.Equal(t, values["DB_PASSWORD"], cfg.Password)

	values["DB_HOST"], values["DB_PORT"] = "2001:db8::1", "6432"
	values["DB_USER"], values["DB_NAME"] = "test+user@tenant", "test db"
	c, err = Load(values.get)
	require.NoError(t, err)
	require.True(t, strings.HasSuffix(c.DatabaseURL, "sslmode=require"))
	cfg, err = pgx.ParseConfig(c.DatabaseURL)
	require.NoError(t, err)
	require.Equal(t, values["DB_HOST"], cfg.Host)
	require.Equal(t, values["DB_NAME"], cfg.Database)
	require.Equal(t, values["DB_USER"], cfg.User)
	require.Equal(t, uint16(6432), cfg.Port)
	require.Equal(t, values["DB_PASSWORD"], cfg.Password)
}

func TestLegacyEnvironment(t *testing.T) {
	values := env{
		"SUBKITE_DATABASE_URL": "postgres://localhost/legacy",
		"SUBKITE_PAYMENT_KEY":  strings.Repeat("cd", 32),
		"SUBKITE_PUBLIC_URL":   "http://127.0.0.1:18091",
	}
	c, err := Load(values.get)
	require.NoError(t, err)
	require.Equal(t, "postgres", c.Driver)
	require.Equal(t, values["SUBKITE_DATABASE_URL"], c.DatabaseURL)
	require.Equal(t, values["SUBKITE_PUBLIC_URL"], c.PublicURL)
	require.Equal(t, values["SUBKITE_PAYMENT_KEY"], hex.EncodeToString(c.Secret))

	values["SUBKITE_DB_DRIVER"], values["SUBKITE_DATABASE_URL"] = "sqlite", "old.db"
	values["APP_SECRET"] = strings.Repeat("ef", 32)
	c, err = Load(values.get)
	require.NoError(t, err)
	require.Equal(t, "sqlite", c.Driver)
	require.Equal(t, "old.db", c.DatabaseURL)
	require.Equal(t, values["APP_SECRET"], hex.EncodeToString(c.Secret))
}

func TestBadSettings(t *testing.T) {
	for key, values := range map[string][]string{
		"DB_DRIVER":    {"mysql"},
		"DB_PASSWORD":  {""},
		"DB_NAME":      {"a/b"},
		"DB_HOST":      {"example.org:5432", "user@example.org", "host/path"},
		"DB_PORT":      {"0", "65536"},
		"DB_SSLMODE":   {"invalid"},
		"APP_PORT":     {"-1", "0", "65536"},
		"APP_URL":      {"ftp://example.org", "http://", "http://host:0", "https://example.org/path", "https://test:private@example.org", "http://host?query", "http://host#"},
		"TZ":           {"invalid/zone"},
		"SETUP_TOKEN":  {"short", strings.Repeat("x", 257), strings.Repeat(" ", 16)},
		"APP_SECRET":   {"short", strings.Repeat("z", 64)},
		"SUBKITE_MODE": {"live"},
	} {
		t.Run(key, func(t *testing.T) {
			for _, val := range values {
				values := env{"DB_DRIVER": "postgres", "DB_PASSWORD": "private"}
				values[key] = val
				_, err := Load(values.get)
				require.ErrorContains(t, err, key)
				require.NotContains(t, err.Error(), "private")
			}
		})
	}
}

func TestIndependentOrigins(t *testing.T) {
	c, err := Load(env{}.get)
	require.NoError(t, err)
	require.Equal(t, "http://localhost:9090", c.AdminURL)
	require.Equal(t, "127.0.0.1:18093", c.AdminAddr)
	c, err = Load(env{"WEB_PORT": "8810", "APP_PORT": "8820", "ADMIN_URL": "https://ops.example.test/", "SUBKITE_ADMIN_ADDR": ":9091"}.get)
	require.NoError(t, err)
	require.Equal(t, "http://localhost:8810", c.PublicURL)
	require.Equal(t, "https://ops.example.test", c.AdminURL)
	require.Equal(t, ":9091", c.AdminAddr)
	require.False(t, c.Secure)
	require.True(t, c.AdminSecure)
	for _, bad := range []env{
		{"ADMIN_URL": "https://admin.example.test/path"},
		{"ADMIN_PORT": "8080"}, {"ADMIN_PORT": "0"}, {"ADMIN_PORT": "65536"},
		{"WEB_URL": "https://test.example", "ADMIN_URL": "https://TEST.EXAMPLE:443"},
		{"WEB_URL": "https://test.example", "ADMIN_URL": "https://test.example:0443"},
		{"WEB_URL": "http://[::1]:8080", "ADMIN_URL": "http://[::1]:08080"},
		{"ADMIN_URL": "https://user:private@example.test"},
	} {
		_, err = Load(bad.get)
		require.ErrorContains(t, err, "ADMIN_")
		require.NotContains(t, err.Error(), "private")
	}
}

func TestPanelOptIn(t *testing.T) {
	cfg, err := Load(env{}.get)
	require.NoError(t, err)
	require.Empty(t, cfg.XUITestPanelID)
	require.Empty(t, cfg.XUIDeliveryPanelID)
	const id = "04b667db-608a-42d9-9ee8-e5fa5070b0a0"
	cfg, err = Load(env{"SUBKITE_XUI_TEST_PANEL_ID": id}.get)
	require.NoError(t, err)
	require.Equal(t, id, cfg.XUITestPanelID)
	require.Empty(t, cfg.XUIDeliveryPanelID)
	cfg, err = Load(env{"SUBKITE_XUI_DELIVERY_PANEL_ID": id}.get)
	require.NoError(t, err)
	require.Equal(t, id, cfg.XUIDeliveryPanelID)
	require.Empty(t, cfg.XUITestPanelID)
	for _, other := range []string{id, "18ccecfe-50ea-4fc5-b3e5-b4fe78c3fb92"} {
		_, err = Load(env{"SUBKITE_XUI_TEST_PANEL_ID": id, "SUBKITE_XUI_DELIVERY_PANEL_ID": other}.get)
		require.ErrorContains(t, err, "mutually exclusive")
		require.NotContains(t, err.Error(), id)
	}
	for _, name := range []string{"SUBKITE_XUI_TEST_PANEL_ID", "SUBKITE_XUI_DELIVERY_PANEL_ID"} {
		for _, invalid := range []string{"true", "*", "https://example.test", id + " ", strings.ToUpper(id), "00000000-0000-0000-0000-000000000000"} {
			_, err = Load(env{name: invalid}.get)
			require.ErrorContains(t, err, name)
			require.NotContains(t, err.Error(), invalid)
		}
	}
}
