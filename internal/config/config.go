// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

// Package config resolves runtime settings. Docker Compose loads .env;
// a standalone executable receives the same settings from its environment.
package config

import (
	"encoding/hex"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
	"unicode"

	"github.com/google/uuid"
)

type Config struct {
	Driver, DatabaseURL string
	Addr, PublicURL     string
	AdminAddr, AdminURL string
	AdminSecure         bool
	Secure, LocalProxy  bool
	SetupToken          string
	XUITestPanelID      string
	XUIDeliveryPanelID  string
	Secret              []byte
}

type Lookup func(string) string

func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func validPort(port string) bool {
	n, err := strconv.ParseUint(port, 10, 16)
	return err == nil && n > 0
}

// ListenAddresses also supplies the healthcheck without requiring database credentials.
func ListenAddresses(get Lookup) (string, string) {
	return first(get("SUBKITE_ADDR"), "127.0.0.1:18090"), first(get("SUBKITE_ADMIN_ADDR"), "127.0.0.1:18093")
}

func origin(raw, name string) (string, bool, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") ||
		(u.Path != "" && u.Path != "/") || strings.ContainsAny(raw, "?#") || strings.HasSuffix(u.Host, ":") || (u.Port() != "" && !validPort(u.Port())) {
		return "", false, errors.New(name + " must be an HTTP(S) origin without credentials, path, query or fragment")
	}
	// Browsers treat decimal ports with leading zeroes as the same origin.
	if port := u.Port(); port != "" {
		u.Host = net.JoinHostPort(u.Hostname(), strings.TrimLeft(port, "0"))
	}
	if (u.Scheme == "http" && u.Port() == "80") || (u.Scheme == "https" && u.Port() == "443") {
		u.Host = strings.TrimSuffix(u.Host, ":"+u.Port())
	}
	return u.Scheme + "://" + u.Host, u.Scheme == "https", nil
}

// Load leaves explicitly supplied secrets out of all diagnostics.
func Load(get Lookup) (Config, error) {
	var c Config
	if m := get("SUBKITE_MODE"); m != "" && m != "demo" {
		return c, errors.New("SUBKITE_MODE only supports demo")
	}
	c.XUITestPanelID = get("SUBKITE_XUI_TEST_PANEL_ID")
	c.XUIDeliveryPanelID = get("SUBKITE_XUI_DELIVERY_PANEL_ID")
	if c.XUITestPanelID != "" && c.XUIDeliveryPanelID != "" {
		return c, errors.New("SUBKITE_XUI_TEST_PANEL_ID and SUBKITE_XUI_DELIVERY_PANEL_ID are mutually exclusive")
	}
	for name, id := range map[string]string{
		"SUBKITE_XUI_TEST_PANEL_ID":     c.XUITestPanelID,
		"SUBKITE_XUI_DELIVERY_PANEL_ID": c.XUIDeliveryPanelID,
	} {
		if id == "" {
			continue
		}
		u, err := uuid.Parse(id)
		if err != nil || u == uuid.Nil || u.String() != id {
			return c, errors.New(name + " must be a SubKite panel UUID or empty")
		}
	}
	if tz := get("TZ"); tz != "" {
		if _, err := time.LoadLocation(tz); err != nil {
			return c, errors.New("invalid TZ, use an IANA time zone")
		}
	}
	port := first(get("WEB_PORT"), get("APP_PORT"), "8080")
	adminPort := first(get("ADMIN_PORT"), "9090")
	if !validPort(port) {
		return c, errors.New("APP_PORT or WEB_PORT must be in 1..65535")
	}
	if !validPort(adminPort) {
		return c, errors.New("ADMIN_PORT must be in 1..65535")
	}
	if strings.TrimLeft(port, "0") == strings.TrimLeft(adminPort, "0") {
		return c, errors.New("ADMIN_PORT must differ from the user port")
	}
	c.Addr, c.AdminAddr = ListenAddresses(get)
	c.LocalProxy = get("SUBKITE_LOCAL_PROXY") == "true"
	var err error
	c.PublicURL, c.Secure, err = origin(first(get("WEB_URL"), get("APP_URL"), get("SUBKITE_PUBLIC_URL"), "http://localhost:"+port), "APP_URL / WEB_URL")
	if err != nil {
		return c, err
	}
	c.AdminURL, c.AdminSecure, err = origin(first(get("ADMIN_URL"), "http://localhost:"+adminPort), "ADMIN_URL")
	if err != nil {
		return c, err
	}
	if strings.EqualFold(c.AdminURL, c.PublicURL) {
		return c, errors.New("ADMIN_URL must differ from the user origin")
	}
	c.SetupToken = get("SETUP_TOKEN")
	if token := c.SetupToken; token != "" && (len(token) < 16 || len(token) > 256 || strings.IndexFunc(token, unicode.IsSpace) >= 0) {
		return c, errors.New("SETUP_TOKEN must be 16 to 256 bytes without whitespace")
	}
	if v := first(get("APP_SECRET"), get("SUBKITE_PAYMENT_KEY")); v != "" {
		c.Secret, err = hex.DecodeString(v)
		if err != nil || len(c.Secret) != 32 {
			return c, errors.New("APP_SECRET must contain 64 hexadecimal characters")
		}
	}
	legacy := get("SUBKITE_DATABASE_URL")
	driver := first(get("DB_DRIVER"), get("SUBKITE_DB_DRIVER"))
	if driver == "" && legacy != "" {
		driver = "postgres"
	}
	switch strings.ToLower(first(driver, "sqlite")) {
	case "sqlite":
		c.Driver = "sqlite"
		c.DatabaseURL = first(get("SQLITE_PATH"), legacy, "subkite.db")
	case "postgres", "pg", "postgresql":
		c.Driver = "postgres"
		if legacy != "" && get("DB_HOST") == "" && get("DB_NAME") == "" {
			c.DatabaseURL = legacy
		} else {
			c.DatabaseURL, err = postgresURL(get)
			if err != nil {
				return c, err
			}
		}
	default:
		return c, errors.New("DB_DRIVER must be sqlite or postgres")
	}
	return c, nil
}

func postgresURL(get Lookup) (string, error) {
	host := first(get("DB_HOST"), "postgres")
	if strings.ContainsAny(host, "/\\@?#,[]") || strings.IndexFunc(host, unicode.IsSpace) >= 0 || (strings.Contains(host, ":") && net.ParseIP(host) == nil) {
		return "", errors.New("DB_HOST must be a hostname or IP address without a port")
	}
	port := first(get("DB_PORT"), "5432")
	if !validPort(port) {
		return "", errors.New("DB_PORT must be in 1..65535")
	}
	name := first(get("DB_NAME"), "subkite")
	if strings.ContainsAny(name, "/\\") || strings.TrimSpace(name) != name {
		return "", errors.New("invalid DB_NAME")
	}
	user := first(get("DB_USER"), "subkite")
	password := first(get("DB_PASSWORD"), get("SUBKITE_DB_PASSWORD"))
	if password == "" {
		return "", errors.New("DB_PASSWORD is required for PostgreSQL")
	}
	mode := get("DB_SSLMODE")
	if mode == "" {
		mode = "require"
		if host == "postgres" {
			mode = "disable"
		}
	}
	switch mode {
	case "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
	default:
		return "", errors.New("invalid DB_SSLMODE")
	}
	dsn := url.URL{Scheme: "postgres", Host: net.JoinHostPort(host, port), User: url.UserPassword(user, password), Path: "/" + name}
	dsn.RawQuery = url.Values{"sslmode": {mode}}.Encode()
	return dsn.String(), nil
}
