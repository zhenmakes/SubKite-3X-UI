// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package settings

import (
	"bytes"
	"crypto/rand"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/store"
)

func TestSMTPPasswordStorage(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)
	password := " " + rand.Text() + " "
	old := store.SiteSetting{Revision: 1}
	body := contract.UpdateSettingsRequest{
		SiteName: "Example", LogoURL: new(""), RegistrationEnabled: new(true), Revision: 1,
		SMTP: contract.SMTPUpdate{Enabled: new(true), Host: new("MAIL.example.test"),
			Port: 587, TLSMode: contract.Starttls, Username: new("mailer"), Password: &password, FromAddress: new("mailer@example.test")},
	}
	first, err := Prepare(body, old, key)
	require.NoError(t, err)
	require.Equal(t, "mail.example.test", first.SmtpHost)
	require.False(t, bytes.Contains(first.SmtpPassword, []byte(password)))
	repeated, err := Prepare(body, old, key)
	require.NoError(t, err)
	require.False(t, bytes.Equal(first.SmtpPassword, repeated.SmtpPassword))

	box, err := passwordCipher(key)
	require.NoError(t, err)
	got, err := box.Open(nil, nil, first.SmtpPassword, passwordContext(first))
	require.NoError(t, err)
	require.True(t, bytes.Equal(got, []byte(password)))
	changed := first
	changed.SmtpHost = "changed.example.test"
	_, err = box.Open(nil, nil, first.SmtpPassword, passwordContext(changed))
	require.Error(t, err)
	_, err = Prepare(body, old, nil)
	require.Error(t, err)
}

func TestSettingsInputs(t *testing.T) {
	for _, value := range []string{"", "/images/brand.svg?size=64", "https://static.example.test:444/logo.png"} {
		require.True(t, validLogo(value), value)
	}
	for _, value := range []string{"javascript:alert(1)", "data:text/html,example", "///example.test", "/%2fexample.test", "/path/../api/settings", "/sub/test", "/\\example.test", "https://example.test:65536", "https://a:b@example.test/image", "https://example.test/x#tag"} {
		require.False(t, validLogo(value), value)
	}
	for _, value := range []string{"smtp", "mail.example.test", "127.0.0.1", "2001:db8::1"} {
		require.True(t, validHost(value), value)
	}
	for _, value := range []string{"-smtp", "https://mailer", "mail:587", "mail..example.test", "[::1]", "mail\nheader", strings.Repeat("a", 64) + ".test"} {
		require.False(t, validHost(value), value)
	}
}
