// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"encoding/hex"
	"errors"
	"net/http"

	"subkite.local/subscriptions/internal/auth"
	"subkite.local/subscriptions/internal/contract"
)

func (a *API) ListSessions(w http.ResponseWriter, r *http.Request) {
	sessions, err := a.auth.Sessions(r, viewer(r).ID)
	out := make([]contract.BrowserSession, 0, len(sessions))
	for _, session := range sessions {
		out = append(out, contract.BrowserSession{
			ID: session.ID, Device: session.Device, Current: session.Current,
			CreatedAt: date(session.CreatedAt), ExpiresAt: date(session.ExpiresAt),
		})
	}
	respond(w, out, err)
}

func (a *API) ChangePassword(w http.ResponseWriter, r *http.Request) {
	var input contract.ChangePasswordInput
	if !readJSON(w, r, &input) {
		return
	}
	if input.CurrentPassword == nil || input.NewPassword == nil || *input.CurrentPassword == "" {
		problem(w, 400, "invalid_password", "请填写当前密码和新密码")
		return
	}
	err := a.auth.ChangePassword(w, r, viewer(r).ID, *input.CurrentPassword, *input.NewPassword)
	switch {
	case errors.Is(err, auth.ErrWrongPassword):
		problem(w, 403, "wrong_password", "当前密码不正确")
	case errors.Is(err, auth.ErrInvalid):
		problem(w, 400, "invalid_password", "新密码须与当前密码不同，至少 8 个字符且最多 72 个字节")
	default:
		respond(w, contract.Message{Message: "密码已更新，其他设备已退出登录"}, err)
	}
}

func (a *API) RevokeSession(w http.ResponseWriter, r *http.Request, id string) {
	if _, err := hex.DecodeString(id); len(id) != 32 || err != nil {
		problem(w, 404, "not_found", "会话不存在或已经失效")
		return
	}
	a.revokeSessions(w, r, id)
}

func (a *API) RevokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	a.revokeSessions(w, r, "")
}

func (a *API) revokeSessions(w http.ResponseWriter, r *http.Request, id string) {
	n, err := a.auth.RevokeSession(r, viewer(r).ID, id)
	if errors.Is(err, auth.ErrInvalid) {
		problem(w, 400, "invalid_session", "请通过退出登录按钮结束当前会话")
		return
	}
	respond(w, contract.SessionsRevoked{Revoked: int(n)}, err)
}
