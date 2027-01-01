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
	"subkite.local/subscriptions/internal/settings"
)

func (a *API) RequestEmailCode(w http.ResponseWriter, r *http.Request) {
	var body contract.EmailCodeRequest
	if !readJSON(w, r, &body) {
		return
	}
	ready, err := a.auth.Initialized(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	if !ready {
		problem(w, 403, "setup_required", "请先完成首次安装")
		return
	}
	q := mailbox.New(a.pool, a.appSecret, mailbox.Transport{})
	err = a.auth.RequestCode(r, body.Email, body.Purpose, a.appSecret, q.Enqueue)
	respond(w, contract.Message{Message: "如邮箱符合条件，验证码将发送到该邮箱，10 分钟内有效"}, err)
}

func (a *API) ResetPassword(w http.ResponseWriter, r *http.Request) {
	var body contract.ResetPasswordRequest
	if !readJSON(w, r, &body) {
		return
	}
	if body.Code == nil || body.Password == nil {
		fail(w, auth.ErrInvalid)
		return
	}
	err := a.auth.ResetPassword(r, body.Email, *body.Code, *body.Password, a.appSecret)
	respond(w, contract.Message{Message: "密码已重置，请使用新密码登录"}, err)
}

// Test messages go only to the authenticated administrator. Do not accept
// SMTP credentials, a custom address, or arbitrary message text here.
func (a *API) TestMail(w http.ResponseWriter, r *http.Request) {
	var body contract.TestMailRequest
	if !readJSON(w, r, &body) {
		return
	}
	ctx := r.Context()
	err := a.pool.InTx(ctx, func(tx *sql.Tx) error {
		var revision int
		var enabled bool
		if err := tx.QueryRowContext(ctx, a.pool.ForUpdate("SELECT revision,smtp_enabled FROM site_settings WHERE id=1")).Scan(&revision, &enabled); err != nil {
			return err
		}
		if revision != body.Revision {
			return settings.ErrConflict
		}
		if !enabled {
			return auth.ErrEmailDisabled
		}
		var recent bool
		now := time.Now()
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM mail_deliveries WHERE kind='test' AND created_at>$1)", now.Add(-time.Minute).UnixMilli()).Scan(&recent); err != nil {
			return err
		}
		if recent {
			return auth.ErrRateLimit
		}
		q := mailbox.New(a.pool, a.appSecret, mailbox.Transport{})
		if err := q.Enqueue(ctx, tx, viewer(r).Email, "test", "", now.Unix()+600); err != nil {
			return err
		}
		return adminLog(r, tx, "site", "mail.test", "")
	})
	if errors.Is(err, settings.ErrConflict) {
		problem(w, 409, "settings_conflict", "设置已更新，请重新加载后再发送测试邮件")
		return
	}
	respond(w, contract.Message{Message: "测试邮件已加入队列，请在发送记录中查看结果"}, err)
}

func templateView(t mailbox.Template, rev int) contract.MailTemplate {
	out := contract.MailTemplate{Kind: t.Kind, Subject: t.Subject, Body: t.Body, Revision: rev}
	for _, d := range mailbox.Defaults() {
		if d.Kind == t.Kind {
			out.DefaultSubject, out.DefaultBody = d.Subject, d.Body
			break
		}
	}
	return out
}

func (a *API) GetMail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out := contract.MailOverview{Deliveries: []contract.MailDelivery{}}
	for _, d := range mailbox.Defaults() {
		t, rev, err := mailbox.LoadTemplate(ctx, a.pool, d.Kind)
		if err != nil {
			fail(w, err)
			return
		}
		out.Templates = append(out.Templates, templateView(t, rev))
	}
	rows, err := a.pool.QueryContext(ctx, `SELECT id,kind,recipient,status,attempts,error_code,created_at,updated_at
		FROM mail_deliveries ORDER BY created_at DESC,id DESC LIMIT 50`)
	if err != nil {
		fail(w, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var item contract.MailDelivery
		var created, updated int64
		if err = rows.Scan(&item.ID, &item.Kind, &item.Recipient, &item.Status, &item.Attempts, &item.ErrorCode, &created, &updated); err != nil {
			fail(w, err)
			return
		}
		item.CreatedAt, item.UpdatedAt = date(time.UnixMilli(created)), date(time.UnixMilli(updated))
		out.Deliveries = append(out.Deliveries, item)
	}
	respond(w, out, rows.Err())
}

func (a *API) SaveMailTemplate(w http.ResponseWriter, r *http.Request) {
	var body contract.MailTemplateInput
	if !readJSON(w, r, &body) {
		return
	}
	why := adminReason(w, body.Reason)
	if why == "" {
		return
	}
	if body.Revision < 1 || body.Revision >= math.MaxInt32 {
		problem(w, 400, "invalid_template", "请先重新加载模板并核对版本")
		return
	}
	t := mailbox.Template{Kind: body.Kind, Subject: body.Subject, Body: body.Body}
	if err := mailbox.Validate(t); err != nil {
		problem(w, 400, "invalid_template", err.Error())
		return
	}
	err := a.pool.InTx(r.Context(), func(tx *sql.Tx) error {
		if err := mailbox.SaveTemplate(r.Context(), tx, t, body.Revision); err != nil {
			return err
		}
		return adminLog(r, tx, t.Kind, "mail.template", why)
	})
	if errors.Is(err, mailbox.ErrRevision) {
		problem(w, 409, "template_conflict", "模板已更新，请重新加载后再修改")
		return
	}
	respond(w, templateView(t, body.Revision+1), err)
}
