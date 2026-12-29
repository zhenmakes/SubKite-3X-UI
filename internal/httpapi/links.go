// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"errors"
	"math"
	"net/http"

	"subkite.local/subscriptions/internal/auth"
	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
)

func (a *API) checkLinkPassword(w http.ResponseWriter, r *http.Request, password string) bool {
	err := a.auth.CheckPassword(r.Context(), viewer(r).ID, password)
	if errors.Is(err, auth.ErrUnauthorized) {
		problem(w, 401, "wrong_password", "当前密码不正确")
		return false
	}
	if err != nil {
		fail(w, err)
		return false
	}
	return true
}

func (a *API) IssueLink(w http.ResponseWriter, r *http.Request, id string) {
	var body contract.LinkRequest
	if !readJSON(w, r, &body) {
		return
	}
	var revision int64
	if body.LinkRevision != nil && *body.LinkRevision != "0" {
		revision = positiveDecimal(*body.LinkRevision, math.MaxInt64)
		if revision == 0 {
			fail(w, commerce.ErrInvalid)
			return
		}
	}
	if !a.checkLinkPassword(w, r, body.Password) {
		return
	}
	uid := viewer(r).ID
	var path string
	var err error
	if body.LinkRevision == nil {
		// Existing integrations that omit the revision retain the original API.
		path, err = a.orders.Issue(r.Context(), uid, id)
	} else {
		path, err = a.orders.IssueAtRevision(r.Context(), uid, id, revision)
	}
	respond(w, contract.DownloadLink{URL: path}, err)
}

func (a *API) RevokeLink(w http.ResponseWriter, r *http.Request, id string) {
	var body contract.RevokeLinkRequest
	if !readJSON(w, r, &body) {
		return
	}
	revision := positiveDecimal(body.LinkRevision, math.MaxInt64)
	if revision == 0 {
		fail(w, commerce.ErrInvalid)
		return
	}
	if !a.checkLinkPassword(w, r, body.Password) {
		return
	}
	err := a.orders.RevokeLink(r.Context(), viewer(r).ID, id, revision)
	respond(w, contract.Message{Message: "订阅链接已撤销"}, err)
}
