// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"database/sql"
	"errors"
	"math"
	"net/http"
	"time"

	"subkite.local/subscriptions/internal/auth"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/mailbox"
	"subkite.local/subscriptions/internal/reminders"
)

var (
	errPreferencesConflict = errors.New("notification preferences changed")
	errEmailUnverified     = errors.New("mail requires verified recipient")
)

func preferenceView(p reminders.Preferences) contract.NotificationPreferences {
	view := func(c reminders.Channels) contract.NotificationChannels {
		return contract.NotificationChannels{Inbox: c.Inbox, Email: c.Email}
	}
	return contract.NotificationPreferences{
		Revision: p.Revision, EmailVerified: p.EmailVerified, EmailAvailable: p.EmailAvailable,
		Expiry: view(p.Expiry), Usage: view(p.Usage), Ticket: view(p.Ticket),
		Payment: view(p.Payment), Delivery: view(p.Delivery),
	}
}

func (a *API) GetNotificationPreferences(w http.ResponseWriter, r *http.Request) {
	p, err := reminders.Load(r.Context(), a.pool, viewer(r).ID)
	respond(w, preferenceView(p), err)
}

func (a *API) UpdateNotificationPreferences(w http.ResponseWriter, r *http.Request) {
	var input contract.NotificationPreferencesInput
	if !readJSON(w, r, &input) {
		return
	}
	groups := [...]contract.NotificationChannelsInput{input.Expiry, input.Usage, input.Ticket, input.Payment, input.Delivery}
	if input.Revision < 1 || input.Revision >= math.MaxInt32 {
		problem(w, 400, "invalid", "请核对通知偏好版本")
		return
	}
	for _, c := range groups {
		if c.Email == nil || c.Inbox == nil {
			problem(w, 400, "invalid", "请提交全部五类通知的站内信与邮件设置")
			return
		}
	}

	ctx, owner := r.Context(), viewer(r).ID
	var current reminders.Preferences
	err := a.pool.InTx(ctx, func(tx *sql.Tx) error {
		// Stabilize SMTP availability, then lock the account even before the
		// first preferences row exists. SQLite already holds the writer lock.
		var locked int
		if err := tx.QueryRowContext(ctx, a.pool.ForShare("SELECT id FROM site_settings WHERE id=1")).Scan(&locked); err != nil {
			return err
		}
		if err := a.auth.LockUserSession(r, tx, owner); err != nil {
			return err
		}
		old, err := reminders.Load(ctx, tx, owner)
		if err != nil {
			return err
		}
		if old.Revision != input.Revision {
			return errPreferencesConflict
		}
		before := [...]reminders.Channels{old.Expiry, old.Usage, old.Ticket, old.Payment, old.Delivery}
		var disabled [len(groups)]bool
		for i, c := range groups {
			disabled[i] = before[i].Email && !*c.Email
			// An outage must not prevent opting out or editing inbox settings.
			if *c.Email && !before[i].Email {
				if !old.EmailAvailable {
					return auth.ErrEmailDisabled
				}
				if !old.EmailVerified {
					return errEmailUnverified
				}
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO notification_preferences
			(owner_id,revision,expiry_inbox,expiry_email,usage_inbox,usage_email,
			 ticket_inbox,ticket_email,payment_inbox,payment_email,delivery_inbox,delivery_email)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
			ON CONFLICT(owner_id) DO UPDATE SET revision=excluded.revision,
			expiry_inbox=excluded.expiry_inbox,expiry_email=excluded.expiry_email,
			usage_inbox=excluded.usage_inbox,usage_email=excluded.usage_email,
			ticket_inbox=excluded.ticket_inbox,ticket_email=excluded.ticket_email,
			payment_inbox=excluded.payment_inbox,payment_email=excluded.payment_email,
			delivery_inbox=excluded.delivery_inbox,delivery_email=excluded.delivery_email`,
			owner, input.Revision+1, input.Expiry.Inbox, input.Expiry.Email, input.Usage.Inbox, input.Usage.Email,
			input.Ticket.Inbox, input.Ticket.Email, input.Payment.Inbox, input.Payment.Email, input.Delivery.Inbox, input.Delivery.Email)
		if err != nil {
			return err
		}
		// Retire both waiting and already queued events. A later opt-in must
		// not revive an earlier message when the worker retries delivery.
		if disabled != [len(groups)]bool{} {
			_, err = tx.ExecContext(ctx, `UPDATE reminder_events SET mail_pending=false,recipient_hash=''
				WHERE owner_id=$1 AND expires_at>$2 AND recipient_hash<>'' AND (
					($3 AND kind IN ('subscription.expiry_7','subscription.expiry_3','subscription.expiry_1')) OR
					($4 AND kind IN ('subscription.usage_80','subscription.usage_90','subscription.exhausted')) OR
					($5 AND kind IN ('ticket.replied','ticket.closed')) OR
					($6 AND kind='payment.applied') OR ($7 AND kind='delivery.delivered'))`,
				owner, time.Now().Unix(), disabled[0], disabled[1], disabled[2], disabled[3], disabled[4])
			if err != nil {
				return err
			}
		}
		if err = adminLog(r, tx, owner, "notification.preferences", ""); err != nil {
			return err
		}
		current, err = reminders.Load(ctx, tx, owner)
		return err
	})
	switch {
	case errors.Is(err, errPreferencesConflict):
		problem(w, 409, "preferences_conflict", "通知偏好已更新，请重新加载后再修改")
	case errors.Is(err, errEmailUnverified):
		problem(w, 403, "email_unverified", "请先验证账号邮箱，再开启邮件提醒")
	default:
		respond(w, preferenceView(current), err)
	}
}

func (a *API) RequestNotificationCode(w http.ResponseWriter, r *http.Request) {
	var body contract.NotificationCodeRequest
	if !readJSON(w, r, &body) {
		return
	}
	if body == nil || len(body) != 0 {
		problem(w, 400, "invalid", "邮箱验证只允许使用当前账号的邮箱")
		return
	}
	queue := mailbox.New(a.pool, a.appSecret, mailbox.Transport{})
	err := a.auth.RequestVerification(r, viewer(r), a.appSecret, queue.Enqueue)
	if errors.Is(err, auth.ErrEmailVerified) {
		problem(w, 409, "email_verified", "当前邮箱已验证，请刷新通知偏好")
		return
	}
	respond(w, contract.Message{Message: "验证码已加入发送队列，10 分钟内有效"}, err)
}

func (a *API) VerifyNotificationEmail(w http.ResponseWriter, r *http.Request) {
	var body contract.NotificationEmailVerification
	if !readJSON(w, r, &body) {
		return
	}
	if body.Code == nil {
		fail(w, auth.ErrCodeInvalid)
		return
	}
	err := a.auth.VerifyEmail(r, viewer(r), *body.Code, a.appSecret)
	switch {
	case errors.Is(err, auth.ErrEmailVerified):
		problem(w, 409, "email_verified", "当前邮箱已验证，请刷新通知偏好")
	case err != nil:
		fail(w, err)
	default:
		a.GetNotificationPreferences(w, r)
	}
}
