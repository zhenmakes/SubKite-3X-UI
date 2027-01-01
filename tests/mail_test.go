// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"bytes"
	"context"
	"crypto/rand"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/mailbox"
	"subkite.local/subscriptions/internal/store"
	"subkite.local/subscriptions/internal/testdb"
)

const (
	mailPath  = "/api/admin/mail"
	codePath  = "/api/auth/email-code"
	resetPath = "/api/auth/reset-password"
)

type mailSink struct {
	to, subject, body string
}

func (s *mailSink) Send(_ context.Context, _ store.SiteSetting, _ []byte, to, subject, body string) error {
	s.to, s.subject, s.body = to, subject, body
	return nil
}

func enableAccountMail(t *testing.T, f shopFixture) contract.UpdateSettingsRequest {
	t.Helper()
	change := settingsChange()
	change.RegistrationEnabled, change.VerifyRegistration, change.PasswordRecovery = new(true), new(true), new(true)
	f.admin.request(t, "POST", settingsPath, change, 400)
	change.SMTP = contract.SMTPUpdate{Enabled: new(true), Host: new("mail.example.test"), Port: 465, TLSMode: contract.TLS, Username: new("sender"), Password: new(rand.Text()), FromAddress: new("sender@example.test")}
	saved := fetch[contract.AdminSettings](t, f.admin, "POST", settingsPath, change)
	require.Equal(t, new(true), saved.VerifyRegistration)
	require.Equal(t, new(true), saved.PasswordRecovery)
	site := fetch[contract.SiteSettings](t, f.guest, "GET", "/api/site", nil)
	require.Equal(t, new(true), site.VerifyRegistration)
	require.Equal(t, new(true), site.PasswordRecovery)
	change.Revision = saved.Revision
	change.SMTP.Password = nil
	return change
}

func TestMailAdminControls(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		f := setupShop(t, pool)
		staff := supportBrowser(t, f.admin, f.owner.origin)
		for _, route := range []struct{ method, path string }{
			{"GET", mailPath}, {"POST", mailPath + "/test"}, {"POST", mailPath + "/template"},
		} {
			staff.request(t, route.method, route.path, nil, 403)
			f.owner.request(t, route.method, route.path, nil, 404)
			newBrowser(t, f.admin.origin).request(t, route.method, route.path, nil, 401)
		}
		f.admin.request(t, "POST", codePath, nil, 404)
		f.admin.request(t, "POST", resetPath, nil, 404)
		f.admin.request(t, "POST", mailPath+"/test", contract.TestMailRequest{Revision: 1}, 403)
		f.guest.request(t, "POST", codePath, contract.EmailCodeRequest{Email: f.creds.Email, Purpose: "reset"}, 403)
		first := fetch[contract.MailOverview](t, f.admin, "GET", mailPath, nil)
		require.Len(t, first.Templates, len(mailbox.Defaults()))
		require.Empty(t, first.Deliveries)
		input := contract.MailTemplateInput{Kind: "register", Subject: "{{site}} 邮箱验证", Body: "缺少占位符", Reason: "修改模板", Revision: 1}
		f.admin.request(t, "POST", mailPath+"/template", input, 400)
		input.Body = "请使用 {{code}}，10 分钟内有效。"
		saved := fetch[contract.MailTemplate](t, f.admin, "POST", mailPath+"/template", input)
		require.Equal(t, 2, saved.Revision)
		require.NotEqual(t, input.Body, saved.DefaultBody)
		f.admin.request(t, "POST", mailPath+"/template", input, 409)
		input.Revision, input.Body, input.Subject = 2, saved.DefaultBody, saved.DefaultSubject
		f.admin.request(t, "POST", mailPath+"/template", input, 200)
		current := enableAccountMail(t, f)
		f.admin.request(t, "POST", mailPath+"/test", contract.TestMailRequest{Revision: 1}, 409)
		f.admin.request(t, "POST", mailPath+"/test", map[string]any{"revision": current.Revision, "email": "other@example.test"}, 400)
		test := contract.TestMailRequest{Revision: current.Revision}
		f.admin.request(t, "POST", mailPath+"/test", test, 200)
		f.admin.request(t, "POST", mailPath+"/test", test, 429)
		key, err := pool.AppSecret(ctx)
		require.NoError(t, err)
		sink := new(mailSink)
		ok, err := mailbox.New(pool, key, sink).ProcessOne(ctx)
		require.NoError(t, err)
		require.True(t, ok && sink.to == "operator@example.test")
		log := fetch[contract.MailOverview](t, f.admin, "GET", mailPath, nil)
		require.Len(t, log.Deliveries, 1)
		require.Equal(t, "sent", log.Deliveries[0].Status)
		require.NotEqual(t, sink.to, log.Deliveries[0].Recipient)
		// An older client saving unrelated settings cannot bypass a verified signup.
		current.VerifyRegistration, current.PasswordRecovery = nil, nil
		next := fetch[contract.AdminSettings](t, f.admin, "POST", settingsPath, current)
		require.Equal(t, new(true), next.VerifyRegistration)
		require.Equal(t, new(true), next.PasswordRecovery)
	})
}

func TestMailFromRequestToAccount(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		f := setupShop(t, pool)
		key, err := pool.AppSecret(ctx)
		require.NoError(t, err)
		sink := new(mailSink)
		q := mailbox.New(pool, key, sink)
		change := enableAccountMail(t, f)
		send := func(email, purpose string) string {
			t.Helper()
			reply := f.guest.request(t, "POST", codePath, contract.EmailCodeRequest{Email: email, Purpose: purpose}, 200)
			ok, err := q.ProcessOne(ctx)
			require.NoError(t, err)
			require.True(t, ok && sink.to == email)
			code := regexp.MustCompile(`[0-9]{6}`).FindString(sink.body)
			require.Len(t, code, 6)
			records := f.admin.request(t, "GET", mailPath, nil, 200)
			for _, b := range [][]byte{reply, records} {
				require.False(t, bytes.Contains(b, []byte(email)) || bytes.Contains(b, []byte(sink.body)))
			}
			return code
		}
		signup := contract.RegistrationRequest{Email: "new-user@example.test", Password: new(rand.Text())}
		f.guest.request(t, "POST", "/api/auth/register", signup, 400)
		code := send(signup.Email, "register")
		signup.Code = &code
		f.guest.request(t, "POST", "/api/auth/register", signup, 200)
		f.guest.request(t, "POST", "/api/auth/register", signup, 400)
		f.guest.request(t, "POST", codePath, contract.EmailCodeRequest{Email: signup.Email, Purpose: "register"}, 429)
		var verified bool
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT email_verified_at IS NOT NULL FROM users WHERE email=$1", signup.Email).Scan(&verified))
		require.True(t, verified)
		reset := contract.ResetPasswordRequest{Email: f.creds.Email, Code: new(send(f.creds.Email, "reset")), Password: new(rand.Text())}
		f.guest.request(t, "POST", resetPath, reset, 200)
		f.guest.request(t, "POST", resetPath, reset, 400)
		f.owner.request(t, "GET", "/api/me", nil, 401)
		f.owner.request(t, "POST", "/api/auth/login", f.creds, 401)
		f.owner.request(t, "POST", "/api/auth/login", contract.Credentials{Email: f.creds.Email, Password: *reset.Password}, 200)
		// A pending code is invalidated even if the feature is enabled again before pickup.
		f.guest.request(t, "POST", codePath, contract.EmailCodeRequest{Email: "cancelled@example.test", Purpose: "register"}, 200)
		change.VerifyRegistration = new(false)
		f.admin.request(t, "POST", settingsPath, change, 200)
		change.VerifyRegistration, change.Revision = new(true), change.Revision+1
		f.admin.request(t, "POST", settingsPath, change, 200)
		ok, err := q.ProcessOne(ctx)
		require.NoError(t, err)
		require.True(t, ok && sink.to == f.creds.Email)
		var clean int
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM mail_deliveries WHERE payload IS NULL AND status IN ('sent','cancelled')").Scan(&clean))
		require.Equal(t, 3, clean)
	})
}
