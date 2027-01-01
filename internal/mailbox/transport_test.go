// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package mailbox

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"io"
	"math/big"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/settings"
	"subkite.local/subscriptions/internal/store"
)

// The relay, account and CA live only for the duration of this test.
func relayCertificate(t *testing.T) (*tls.Config, *x509.CertPool) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	spec := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, spec, spec, pub, priv)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: priv}}, MinVersion: tls.VersionTLS12}, roots
}

func relaySettings(t *testing.T, port int, mode, user, pass string, key []byte) store.SiteSetting {
	t.Helper()
	body := contract.UpdateSettingsRequest{
		Revision: 1, SiteName: "测试站点", LogoURL: new(""), RegistrationEnabled: new(true),
		SMTP: contract.SMTPUpdate{Enabled: new(true), Host: new("127.0.0.1"), Port: port, TLSMode: contract.SMTPMode(mode),
			Username: &user, Password: &pass, FromAddress: new("mailer@example.test")},
	}
	p, err := settings.Prepare(body, store.SiteSetting{Revision: 1}, key)
	require.NoError(t, err)
	return store.SiteSetting{SmtpEnabled: true, SmtpHost: p.SmtpHost, SmtpPort: p.SmtpPort, SmtpTlsMode: p.SmtpTlsMode,
		SmtpFromAddress: p.SmtpFromAddress, SmtpUsername: p.SmtpUsername, SmtpPassword: p.SmtpPassword}
}

func TestTransportEncryptedRelay(t *testing.T) {
	for _, tc := range []struct{ mode, auth, fault, want string }{
		{"tls", "PLAIN", "", ""},
		{"starttls", "LOGIN", "", ""},
		{"starttls", "", "lost quit", ""},
		{"starttls", "PLAIN", "no upgrade", "smtp_tls"},
		{"tls", "PLAIN", "untrusted", "smtp_tls"},
		{"tls", "PLAIN", "auth", "smtp_auth"},
		{"tls", "", "temporary", "smtp_temporary"},
		{"tls", "", "rejected", "smtp_rejected"},
		{"starttls", "", "cancel", "smtp_network"},
	} {
		t.Run(tc.mode+" "+tc.auth+" "+tc.fault, func(t *testing.T) {
			ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
			require.NoError(t, err)
			defer ln.Close()
			deadline := time.Now().Add(6 * time.Second)
			require.NoError(t, ln.SetDeadline(deadline))
			conf, roots := relayCertificate(t)
			if tc.fault == "untrusted" {
				roots = x509.NewCertPool()
			}
			key := make([]byte, 32)
			rand.Read(key)
			var user, pass string
			if tc.auth != "" {
				user, pass = "sender", " "+rand.Text()+" "
			}
			site := relaySettings(t, ln.Addr().(*net.TCPAddr).Port, tc.mode, user, pass, key)
			ctx, cancel := context.WithDeadline(t.Context(), deadline)
			defer cancel()
			const to = "recipient@example.test"
			subject := strings.Repeat("【验证码】本地测试邮件", 10)
			body := "您好，验证码为 001789。\n.\n" + strings.Repeat("正文", 120)
			result := make(chan error, 1)
			go func() {
				defer ln.Close() // Also unblock Accept if a local dial is denied.
				result <- Transport{roots: roots}.Send(ctx, site, key, to, subject, body)
			}()
			conn, err := ln.Accept()
			require.NoError(t, err)
			defer conn.Close()
			require.NoError(t, conn.SetDeadline(deadline))
			peer := textproto.NewConn(conn)
			say := func(line string) {
				t.Helper()
				require.NoError(t, peer.PrintfLine("%s", line))
			}
			expect := func(expected string) {
				t.Helper()
				line, err := peer.ReadLine()
				require.NoError(t, err)
				// Do not echo the credential even on mismatch.
				require.True(t, expected == line, "unexpected SMTP command")
			}
			checkResult := func() {
				t.Helper()
				err := <-result
				require.Equal(t, tc.want, ErrorCode(err))
				require.Equal(t, tc.want == "smtp_temporary" || tc.want == "smtp_network", Retryable(err))
				if err != nil {
					require.Equal(t, tc.want, err.Error())
				}
			}
			if tc.fault == "cancel" {
				cancel()
				checkResult()
				return
			}
			if tc.mode == "starttls" {
				say("220 localhost")
				expect("EHLO localhost")
				if tc.fault == "no upgrade" {
					say("250-localhost\r\n250 AUTH PLAIN")
					// No credentials are sent, even when AUTH was advertised.
					_, err = peer.ReadLine()
					require.Error(t, err)
					checkResult()
					return
				}
				say("250-localhost\r\n250 STARTTLS")
				expect("STARTTLS")
				say("220 begin")
			}
			secure := tls.Server(conn, conf)
			err = secure.Handshake()
			if tc.fault == "untrusted" {
				require.Error(t, err)
				checkResult()
				return
			}
			require.NoError(t, err)
			peer = textproto.NewConn(secure)
			if tc.mode == "tls" {
				say("220 localhost")
			}
			expect("EHLO localhost")
			if tc.auth == "" {
				say("250 localhost")
			} else {
				say("250-localhost\r\n250 AUTH " + tc.auth)
				encode := func(v string) string { return base64.StdEncoding.EncodeToString([]byte(v)) }
				if tc.auth == "PLAIN" {
					expect("AUTH PLAIN " + encode("\x00"+user+"\x00"+pass))
				} else {
					expect("AUTH LOGIN")
					say("334 " + encode("Username:"))
					expect(encode(user))
					say("334 " + encode("Password:"))
					expect(encode(pass))
				}
				if tc.fault == "auth" {
					say("535 private " + pass)
					expect("*")
					say("501 aborted")
					expect("QUIT")
					say("221 goodbye")
					checkResult()
					return
				}
				say("235 ok")
			}
			expect("MAIL FROM:<" + site.SmtpFromAddress + ">")
			say("250 ok")
			expect("RCPT TO:<" + to + ">")
			if tc.fault == "temporary" || tc.fault == "rejected" {
				if tc.fault == "temporary" {
					say("450 try later " + to)
				} else {
					say("550 invalid recipient " + to)
				}
				checkResult()
				return
			}
			say("250 ok")
			expect("DATA")
			say("354 continue")
			raw, err := peer.ReadDotBytes()
			require.NoError(t, err)
			for line := range bytes.SplitSeq(raw, []byte("\n")) {
				require.Less(t, len(line), 998)
			}
			say("250 accepted")
			expect("QUIT")
			if tc.fault == "lost quit" {
				conn.Close()
			} else {
				say("221 goodbye")
			}
			checkResult()
			m, err := mail.ReadMessage(bytes.NewReader(raw))
			require.NoError(t, err)
			require.Equal(t, "<"+to+">", m.Header.Get("To"))
			require.Equal(t, "<"+site.SmtpFromAddress+">", m.Header.Get("From"))
			require.NotEmpty(t, m.Header.Get("Message-ID"))
			_, err = m.Header.Date()
			require.NoError(t, err)
			title, err := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
			require.NoError(t, err)
			require.Equal(t, subject, title)
			require.Equal(t, "quoted-printable", m.Header.Get("Content-Transfer-Encoding"))
			text, err := io.ReadAll(quotedprintable.NewReader(m.Body))
			require.NoError(t, err)
			require.Equal(t, body, strings.TrimSuffix(string(text), "\n"))
		})
	}
}

func TestTransportGuardrails(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)
	site := relaySettings(t, 587, "starttls", "sender", rand.Text(), key)
	// A cancelled context prevents network access even if a preflight guard regresses.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	send := func(s store.SiteSetting, to, subject string) {
		t.Helper()
		err := (Transport{}).Send(ctx, s, key, to, subject, "text")
		require.Equal(t, "smtp_config", ErrorCode(err))
		require.False(t, Retryable(err))
	}
	for _, bad := range []string{"", "two@example.test, second@example.test", "a@example.test\r\nBcc: b@example.test", "Person <a@example.test>"} {
		send(site, bad, "subject")
	}
	send(site, "to@example.test", "bad\nheader")
	for _, change := range []func(*store.SiteSetting){
		func(s *store.SiteSetting) { s.SmtpEnabled = false },
		func(s *store.SiteSetting) { s.SmtpTlsMode = "plain" },
		func(s *store.SiteSetting) { s.SmtpUsername = "other" },
		func(s *store.SiteSetting) { s.SmtpPort++ },
		func(s *store.SiteSetting) { s.SmtpPassword = nil },
		func(s *store.SiteSetting) { s.SmtpFromAddress = "a@example.test\nBcc: b@example.test" },
	} {
		changed := site
		change(&changed)
		send(changed, "to@example.test", "subject")
	}
	require.Equal(t, "smtp_unknown", ErrorCode(errors.New("sensitive")))
	require.True(t, Retryable(context.DeadlineExceeded))
	require.False(t, Retryable(nil))
}
