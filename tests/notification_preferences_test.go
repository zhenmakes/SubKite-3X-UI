// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"bytes"
	"encoding/json"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/mailbox"
	"subkite.local/subscriptions/internal/testdb"
)

const (
	preferencesPath      = notificationsPath + "/preferences"
	verificationCodePath = notificationsPath + "/verify-code"
	verifyEmailPath      = notificationsPath + "/verify-email"
)

func TestNotificationPreferences(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		f := setupShop(t, pool)
		for _, route := range []struct{ method, path string }{
			{"GET", preferencesPath}, {"POST", preferencesPath}, {"POST", verificationCodePath}, {"POST", verifyEmailPath},
		} {
			f.guest.request(t, route.method, route.path, nil, 401)
			f.admin.request(t, route.method, route.path, nil, 404)
		}
		creds := register(t, f.guest)
		id := fetch[contract.User](t, f.guest, "GET", "/api/me", nil).ID
		f.admin.request(t, "POST", "/api/admin/users/"+id+"/support", supportChange(true, 1, "安排客服"), 200)
		second := supportLogin(t, f.owner.origin, creds, id, "support")

		inbox := contract.NotificationChannels{Inbox: true}
		initial := contract.NotificationPreferences{Revision: 1, Expiry: inbox, Usage: inbox, Ticket: inbox, Payment: inbox, Delivery: inbox}
		require.Equal(t, initial, fetch[contract.NotificationPreferences](t, f.owner, "GET", preferencesPath, nil))
		f.owner.request(t, "POST", verificationCodePath, map[string]string{}, 403)
		f.owner.request(t, "POST", verifyEmailPath, map[string]string{"code": "123456"}, 403)
		f.owner.request(t, "POST", preferencesPath, initial, 400)
		f.owner.request(t, "POST", preferencesPath, map[string]any{"revision": 1, "usage": inbox}, 400)
		base := contract.NotificationChannelsInput{Inbox: new(true), Email: new(false)}
		in := contract.NotificationPreferencesInput{Revision: 1, Expiry: base, Usage: base, Ticket: base, Payment: base, Delivery: base}
		in.Payment.Email = nil
		f.owner.request(t, "POST", preferencesPath, in, 400)
		in.Payment.Email = new(true)
		in.Usage.Inbox = new(false)
		in.Delivery.Inbox, in.Delivery.Email = new(false), new(true)
		f.owner.request(t, "POST", preferencesPath, in, 403)

		change := enableAccountMail(t, f)
		change.VerifyRegistration, change.PasswordRecovery = new(false), new(false)
		change.Revision = fetch[contract.AdminSettings](t, f.admin, "POST", settingsPath, change).Revision
		initial.EmailAvailable = true
		require.Equal(t, initial, fetch[contract.NotificationPreferences](t, f.owner, "GET", preferencesPath, nil))
		require.Contains(t, string(f.owner.request(t, "POST", preferencesPath, in, 403)), "email_unverified")
		f.owner.request(t, "POST", verificationCodePath, map[string]string{"email": creds.Email}, 400)
		f.owner.request(t, "POST", codePath, contract.EmailCodeRequest{Email: f.creds.Email, Purpose: "verify"}, 400)
		reply := f.owner.request(t, "POST", verificationCodePath, map[string]string{}, 200)
		f.owner.request(t, "POST", verificationCodePath, map[string]string{}, 429)
		key, err := pool.AppSecret(ctx)
		require.NoError(t, err)
		sink := new(mailSink)
		ok, err := mailbox.New(pool, key, sink).ProcessOne(ctx)
		require.NoError(t, err)
		require.True(t, ok && sink.to == f.creds.Email)
		code := regexp.MustCompile("[0-9]{6}").FindString(sink.body)
		require.Len(t, code, 6)
		require.False(t, bytes.Contains(reply, []byte(code)) || bytes.Contains(reply, []byte(f.creds.Email)))
		verify := map[string]string{"code": code}
		second.request(t, "POST", verifyEmailPath, verify, 400)
		f.owner.request(t, "POST", verifyEmailPath, map[string]string{"code": code, "email": creds.Email}, 400)
		f.owner.request(t, "POST", verifyEmailPath, map[string]string{}, 400)
		verified := initial
		verified.EmailVerified = true
		require.Equal(t, verified, fetch[contract.NotificationPreferences](t, f.owner, "POST", verifyEmailPath, verify))
		f.owner.request(t, "POST", verifyEmailPath, verify, 409)
		f.owner.request(t, "POST", verificationCodePath, map[string]string{}, 409)
		expected := verified
		expected.Revision = 2
		expected.Usage.Inbox = false
		expected.Payment.Email = true
		expected.Delivery.Inbox, expected.Delivery.Email = false, true
		require.Equal(t, expected, fetch[contract.NotificationPreferences](t, f.owner, "POST", preferencesPath, in))
		f.owner.request(t, "POST", preferencesPath, in, 409)
		require.Equal(t, expected, fetch[contract.NotificationPreferences](t, f.owner, "GET", preferencesPath, nil))
		require.Equal(t, initial, fetch[contract.NotificationPreferences](t, second, "GET", preferencesPath, nil))
		var count int
		ownerID := fetch[contract.User](t, f.owner, "GET", "/api/me", nil).ID
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM audit_log WHERE action='notification.preferences' AND actor_id=$1 AND subject=$2", ownerID, ownerID).Scan(&count))
		require.Equal(t, 1, count)

		// A temporary SMTP outage permits keeping or removing an old opt-in.
		change.SMTP.Enabled = new(false)
		f.admin.request(t, "POST", settingsPath, change, 200)
		in.Revision = 2
		in.Ticket.Email = new(true)
		f.owner.request(t, "POST", preferencesPath, in, 403)
		in.Ticket.Email, in.Ticket.Inbox, in.Delivery.Email = new(false), new(false), new(false)
		expected.Revision = 3
		expected.Ticket.Inbox, expected.EmailAvailable, expected.Delivery.Email = false, false, false
		require.Equal(t, expected, fetch[contract.NotificationPreferences](t, f.owner, "POST", preferencesPath, in))
	})
}

func TestNotificationPreferencesOptOutRetiresOnlySelectedMail(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		f := setupShop(t, pool)
		enableAccountMail(t, f)
		_, err := pool.ExecContext(ctx, "UPDATE users SET email_verified_at=CURRENT_TIMESTAMP WHERE email=$1", f.creds.Email)
		require.NoError(t, err)
		base := contract.NotificationChannelsInput{Inbox: new(true), Email: new(false)}
		input := contract.NotificationPreferencesInput{Revision: 1, Expiry: base, Usage: base, Ticket: base, Payment: base, Delivery: base}
		input.Ticket.Email, input.Delivery.Email = new(true), new(true)
		save := func() {
			t.Helper()
			input.Revision = fetch[contract.NotificationPreferences](t, f.owner, "POST", preferencesPath, input).Revision
		}
		save()
		ticket := fetch[contract.TicketDetail](t, f.owner, "POST", ticketsPath, ticketInput()).Ticket
		reply := adminTicketsPath + "/" + ticket.ID + "/reply"
		ticket = fetch[contract.TicketDetail](t, f.admin, "POST", reply, ticketReply(ticket.Revision, "请查看账户页面", false)).Ticket
		key, err := pool.AppSecret(ctx)
		require.NoError(t, err)
		sink := new(mailSink)
		queue := mailbox.New(pool, key, sink)
		promote := func(want bool) {
			t.Helper()
			ok, err := queue.PromoteOne(ctx)
			require.NoError(t, err)
			require.Equal(t, want, ok)
		}
		promote(true)
		// One ticket message is already queued, another still awaits promotion.
		f.admin.request(t, "POST", reply, ticketReply(ticket.Revision, "已处理完成", true), 200)
		grantAndWait(t, f.admin, f.owner, f.purchase(t))
		input.Ticket.Email, input.Delivery.Inbox = new(false), new(false)
		save()
		input.Ticket.Email = new(true)
		save()

		ok, err := queue.ProcessOne(ctx)
		require.NoError(t, err)
		require.True(t, ok && sink.to == "")
		var retired int
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM reminder_events WHERE kind IN ('ticket.replied','ticket.closed') AND NOT mail_pending AND recipient_hash=''").Scan(&retired))
		require.Equal(t, 2, retired)
		promote(true)
		promote(false)
		ok, err = queue.ProcessOne(ctx)
		require.NoError(t, err)
		require.True(t, ok && sink.to == f.creds.Email)
	})
}

func TestNotificationPreferencesConcurrentFirstSave(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		saved := make(chan bool, 2)
		t.Run("same revision", func(t *testing.T) {
			for _, name := range []string{"mute", "keep"} {
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					base := contract.NotificationChannelsInput{Inbox: new(true), Email: new(false)}
					input := contract.NotificationPreferencesInput{Revision: 1, Expiry: base, Usage: base, Ticket: base, Payment: base, Delivery: base}
					input.Ticket.Inbox = new(name == "keep")
					result := f.owner.request(t, "POST", preferencesPath, input, 200, 409)
					var problem contract.Error
					require.NoError(t, json.Unmarshal(result, &problem))
					if problem.Code != "" {
						require.Equal(t, "preferences_conflict", problem.Code)
						return
					}
					saved <- *input.Ticket.Inbox
				})
			}
		})
		require.Len(t, saved, 1)
		p := fetch[contract.NotificationPreferences](t, f.owner, "GET", preferencesPath, nil)
		require.Equal(t, 2, p.Revision)
		require.Equal(t, <-saved, p.Ticket.Inbox)
	})
}

func TestNotificationVerificationDiscardOnSMTPDisable(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		f := setupShop(t, pool)
		change := enableAccountMail(t, f)
		f.owner.request(t, "POST", verificationCodePath, map[string]string{}, 200)
		change.VerifyRegistration, change.PasswordRecovery, change.SMTP.Enabled = new(false), new(false), new(false)
		change.Revision = fetch[contract.AdminSettings](t, f.admin, "POST", settingsPath, change).Revision
		change.SMTP.Enabled = new(true)
		f.admin.request(t, "POST", settingsPath, change, 200)
		key, err := pool.AppSecret(ctx)
		require.NoError(t, err)
		sink := new(mailSink)
		ok, err := mailbox.New(pool, key, sink).ProcessOne(ctx)
		require.NoError(t, err)
		require.True(t, ok)
		require.Empty(t, sink.to)
		var count int
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM auth_email_codes WHERE purpose='verify'").Scan(&count))
		require.Zero(t, count)
	})
}
