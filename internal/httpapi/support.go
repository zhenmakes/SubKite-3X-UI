// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/store"
)

// Explicitly enumerate the management endpoints available to support staff.
// New administrative routes remain private unless they are added here.
func supportRoute(r *http.Request) bool {
	const base = "/api/admin/tickets"
	if r.URL.Path == base {
		return r.Method == http.MethodGet
	}
	path, ok := strings.CutPrefix(r.URL.Path, base+"/")
	if !ok {
		return false
	}
	id, op, _ := strings.Cut(path, "/")
	if id == "" || id == "." || id == ".." {
		return false
	}
	return r.Method == http.MethodGet && (op == "" || op == "context") ||
		r.Method == http.MethodPost && op == "reply"
}

func (a *API) SetSupport(w http.ResponseWriter, r *http.Request, id string) {
	var input contract.SupportChange
	if !readJSON(w, r, &input) {
		return
	}
	reason := adminReason(w, input.Reason)
	if reason == "" {
		return
	}
	uid, err := uuid.Parse(id)
	if err != nil || uid.String() != id || input.Enabled == nil || input.Revision < 1 || input.Revision > 1<<31-1 {
		fail(w, commerce.ErrInvalid)
		return
	}
	action := "user.support_revoked"
	if *input.Enabled {
		action = "user.support_granted"
	}
	ctx := r.Context()
	err = a.pool.InTx(ctx, func(tx *sql.Tx) error {
		// The role, state and revision predicates are checked again at write time.
		// A database trigger revokes every session when support_enabled changes.
		var next int
		e := tx.QueryRowContext(ctx, `UPDATE users SET support_enabled=$1,support_revision=support_revision+1
   WHERE id=$2 AND role='user' AND support_revision=$3 AND support_enabled<>$1
   AND (disabled_at IS NULL OR NOT $1) RETURNING support_revision`, *input.Enabled, id, input.Revision).Scan(&next)
		if errors.Is(e, sql.ErrNoRows) {
			return commerce.ErrConflict
		}
		if e != nil {
			return e
		}
		return adminLog(r, tx, id, action, reason)
	})
	if errors.Is(err, commerce.ErrConflict) {
		problem(w, 409, "support_conflict", "账号状态或客服权限已变更，请刷新用户列表后核对")
		return
	}
	respond(w, contract.Message{Message: "客服权限已更新，该账号需要重新登录"}, err)
}

// The resource and its owner come only from the stored ticket. Never take
// either identifier from a caller-supplied order or subscription parameter.
func (a *API) AdminTicketContext(w http.ResponseWriter, r *http.Request, id string) {
	ctx := r.Context()
	var owner string
	var out contract.TicketContext
	if _, err := uuid.Parse(id); err != nil {
		fail(w, sql.ErrNoRows)
		return
	}
	err := a.pool.QueryRowContext(ctx, `SELECT owner_id,resource_type,resource_id FROM tickets WHERE id=$1`, id).
		Scan(&owner, &out.ResourceType, &out.ResourceID)
	if err != nil {
		fail(w, err)
		return
	}
	switch out.ResourceType {
	case "order":
		order, e := a.q.OwnedOrder(ctx, store.OwnedOrderParams{ID: out.ResourceID, OwnerID: owner})
		if e != nil {
			fail(w, e)
			return
		}
		out.PlanName = order.PlanName
		out.Status = commerce.OrderStatus(order, time.Now())
		out.Lines = publicLines(order.LineSnapshot)
		out.UpdatedAt = date(order.CreatedAt.Time)
		if order.GrantedAt.Valid {
			out.UpdatedAt = date(order.GrantedAt.Time)
		} else if order.PaidAt.Valid {
			out.UpdatedAt = date(order.PaidAt.Time)
		}
	case "subscription":
		sub, e := a.q.FindSubscription(ctx, out.ResourceID)
		if e != nil {
			fail(w, e)
			return
		}
		if sub.OwnerID != owner {
			fail(w, sql.ErrNoRows)
			return
		}
		out.PlanName = sub.PlanName
		out.Status = commerce.SubscriptionStatus(sub, time.Now())
		out.Lines = publicLines(sub.LineSnapshot)
		out.ExpiresAt = date(sub.ExpiresAt.Time)
		out.UpdatedAt = date(sub.UpdatedAt.Time)
	default:
		fail(w, sql.ErrNoRows)
		return
	}
	respond(w, out, nil)
}
