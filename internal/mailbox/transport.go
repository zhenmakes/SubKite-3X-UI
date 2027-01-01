// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package mailbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"subkite.local/subscriptions/internal/settings"
	"subkite.local/subscriptions/internal/store"
)

// Transport enforces verified TLS even for anonymous relays. Production
// connections use the operating system's roots. Tests use a private CA.
type Transport struct {
	roots *x509.CertPool
}

type smtpFailure string

const (
	configFailure smtpFailure = "smtp_config"
	tlsFailure    smtpFailure = "smtp_tls"
	authFailure   smtpFailure = "smtp_auth"
	rejected      smtpFailure = "smtp_rejected"
	temporary     smtpFailure = "smtp_temporary"
	network       smtpFailure = "smtp_network"
	timeout       smtpFailure = "smtp_timeout"
)

func (f smtpFailure) Error() string { return string(f) }

// ErrorCode is safe to persist. Neither server replies nor connection and
// credential details are suitable for logs or for a browser response.
func ErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var failure smtpFailure
	if errors.As(err, &failure) {
		return failure.Error()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return string(timeout)
	}
	return "smtp_unknown"
}

func Retryable(err error) bool {
	switch smtpFailure(ErrorCode(err)) {
	case temporary, network, timeout:
		return true
	}
	return false
}

func classify(err error, fallback smtpFailure) error {
	var reply *textproto.Error
	var problem net.Error
	switch {
	case errors.As(err, &reply) && reply.Code/100 == 4:
		return temporary
	case errors.As(err, &reply):
		return fallback
	case errors.As(err, &problem) && problem.Timeout():
		return timeout
	case errors.As(err, &problem), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, net.ErrClosed):
		return network
	}
	return fallback
}

func validRecipient(to string) bool {
	if len(to) > 254 || !validLine(to) || strings.LastIndexByte(to, '@') > 64 {
		return false
	}
	addr, err := mail.ParseAddress(to)
	return err == nil && addr.Address == to && addr.Name == ""
}

func smtpMessage(from, to, subject, body string) []byte {
	var out bytes.Buffer
	domain := from[strings.LastIndexByte(from, '@')+1:]
	fmt.Fprintf(&out, "From: <%s>\r\nTo: <%s>\r\n", from, to)
	fmt.Fprintf(&out, "Date: %s\r\nMessage-ID: <%s@%s>\r\n", time.Now().UTC().Format(time.RFC1123Z), rand.Text(), domain)
	s := mime.BEncoding.Encode("UTF-8", subject)
	if s != subject {
		// Fold between the MIME encoded words, never within one.
		s = strings.ReplaceAll(s, " ", "\r\n ")
	}
	fmt.Fprintf(&out, "Subject: %s\r\n", s)
	out.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n")
	qp := quotedprintable.NewWriter(&out)
	_, _ = io.WriteString(qp, body)
	_ = qp.Close()
	return out.Bytes()
}

// Send sends exactly one envelope to the saved SMTP endpoint. All protocol
// phases, including server greetings and authentication, share a deadline.
func (t Transport) Send(parent context.Context, site store.SiteSetting, key []byte, to, subject, body string) error {
	if (site.SmtpTlsMode != "tls" && site.SmtpTlsMode != "starttls") || !validRecipient(to) ||
		!validLine(subject) || !validBody(body) {
		return configFailure
	}
	password, err := settings.OpenSMTPPassword(key, site)
	if err != nil {
		return configFailure
	}
	defer clear(password)
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	host := site.SmtpHost
	addr := net.JoinHostPort(host, strconv.Itoa(int(site.SmtpPort)))
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return classify(err, network)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return network
	}

	cfg := &tls.Config{ServerName: host, RootCAs: t.roots, MinVersion: tls.VersionTLS12}
	wire := conn
	if site.SmtpTlsMode == "tls" {
		secure := tls.Client(conn, cfg)
		if err := secure.HandshakeContext(ctx); err != nil {
			return classify(err, tlsFailure)
		}
		wire = secure
	}
	client, err := smtp.NewClient(wire, host)
	if err != nil {
		return classify(err, rejected)
	}
	if err := client.Hello("localhost"); err != nil {
		return classify(err, rejected)
	}
	if site.SmtpTlsMode == "starttls" {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return tlsFailure
		}
		if err := client.StartTLS(cfg); err != nil {
			return classify(err, tlsFailure)
		}
	}
	if state, ok := client.TLSConnectionState(); !ok || !state.HandshakeComplete || len(state.VerifiedChains) == 0 {
		return tlsFailure
	}

	if site.SmtpUsername != "" {
		if err := authenticate(client, host, site.SmtpUsername, password); err != nil {
			return classify(err, authFailure)
		}
	}
	if utf8.RuneCountInString(to) != len(to) || utf8.RuneCountInString(site.SmtpFromAddress) != len(site.SmtpFromAddress) {
		if ok, _ := client.Extension("SMTPUTF8"); !ok {
			return rejected
		}
	}
	if err = client.Mail(site.SmtpFromAddress); err != nil {
		return classify(err, rejected)
	}
	if err = client.Rcpt(to); err != nil {
		return classify(err, rejected)
	}
	data, err := client.Data()
	if err != nil {
		return classify(err, rejected)
	}
	if _, err = data.Write(smtpMessage(site.SmtpFromAddress, to, subject, body)); err != nil {
		return classify(err, network)
	}
	if err = data.Close(); err != nil {
		return classify(err, rejected)
	}
	// DATA was accepted. A lost QUIT reply must not enqueue a duplicate.
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	_ = client.Quit()
	return nil
}

func authenticate(client *smtp.Client, host, user string, password []byte) error {
	_, methods := client.Extension("AUTH")
	var login bool
	for _, mechanism := range strings.Fields(strings.ToUpper(methods)) {
		switch mechanism {
		case "PLAIN":
			return client.Auth(smtp.PlainAuth("", user, string(password), host))
		case "LOGIN":
			login = true
		}
	}
	if login {
		return client.Auth(&loginAuth{user: user, password: password})
	}
	return authFailure
}

// Some relays advertise only LOGIN. Refuse any extra challenge beyond the
// username and password, and never start this exchange before the TLS upgrade.
type loginAuth struct {
	user     string
	password []byte
	step     int
}

func (a *loginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS {
		return "", nil, authFailure
	}
	return "LOGIN", nil, nil
}

func (a *loginAuth) Next(_ []byte, more bool) ([]byte, error) {
	if !more {
		if a.step != 2 {
			return nil, authFailure
		}
		return nil, nil
	}
	a.step++
	switch a.step {
	case 1:
		return []byte(a.user), nil
	case 2:
		return a.password, nil
	}
	return nil, authFailure
}
