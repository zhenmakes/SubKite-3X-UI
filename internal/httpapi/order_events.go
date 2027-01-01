// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"database/sql"
	"math"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
)

func (a *API) ListOrderEvents(w http.ResponseWriter, r *http.Request, id string, params contract.ListOrderEventsParams) {
	a.orderEvents(w, r, id, params.Before, false)
}

func (a *API) AdminOrderEvents(w http.ResponseWriter, r *http.Request, id string, params contract.AdminOrderEventsParams) {
	a.orderEvents(w, r, id, params.Before, true)
}

const orderEventPageSize = 30

func (a *API) orderEvents(w http.ResponseWriter, r *http.Request, id string, before *string, admin bool) {
	if len(id) > 128 || !utf8.ValidString(id) || strings.ContainsRune(id, 0) {
		fail(w, sql.ErrNoRows)
		return
	}
	user := viewer(r)
	args := []any{id, user.ID, admin && user.Role == "admin"}
	// Keep the owner check and event read in one snapshot. An empty history
	// yields one NULL row for an accessible order and no row for other orders.
	// Never expose raw audit details or implicitly publish new audit actions.
	query := `SELECT l.id,l.action,l.created_at
        FROM orders o LEFT JOIN audit_log l ON l.subject=o.id
        AND (l.action IN ('order.created','order.xui_auto','order.cancelled','order.granted','payment.alipay_checkout','payment.stripe_checkout','payment.epusdt_checkout','payment.applied','payment.review',
            'payment.checking','payment.returned','delivery.partial','delivery.failed',
            'delivery.retry','delivery.delivered','refund.requested','refund.rejected',
            'refund.refunded','refund.failed','order.compensation_applied')
            OR ($3 AND l.action IN ('refund.approved','refund.check','refund.attention','order.compensated')))`
	if before != nil {
		cursor := positiveDecimal(*before, math.MaxInt64)
		if cursor == 0 {
			fail(w, commerce.ErrInvalid)
			return
		}
		args = append(args, cursor)
		query += " AND l.id<$4"
	}
	query += " WHERE o.id=$1 AND (o.owner_id=$2 OR $3) ORDER BY l.id DESC LIMIT " + strconv.Itoa(orderEventPageSize+1)
	rows, err := a.pool.QueryContext(r.Context(), query, args...)
	if err != nil {
		fail(w, err)
		return
	}
	defer rows.Close()
	result := contract.OrderEventPage{Items: make([]contract.OrderEvent, 0, orderEventPageSize)}
	var lastID int64
	found := false
	for rows.Next() {
		found = true
		if len(result.Items) == orderEventPageSize {
			result.NextBefore = decimal(lastID)
			break
		}
		var eventID sql.NullInt64
		var action sql.NullString
		var created sql.NullTime
		if err = rows.Scan(&eventID, &action, &created); err != nil {
			fail(w, err)
			return
		}
		if eventID.Valid {
			lastID = eventID.Int64
			result.Items = append(result.Items, contract.OrderEvent{Kind: action.String, CreatedAt: date(created.Time)})
		}
	}
	if err = rows.Err(); err == nil && !found {
		err = sql.ErrNoRows
	}
	respond(w, result, err)
}
