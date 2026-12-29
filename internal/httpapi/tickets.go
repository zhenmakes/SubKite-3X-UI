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
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/tickets"
)

const ticketPageSize = 20

func (a *API) ListTickets(w http.ResponseWriter, r *http.Request, params contract.ListTicketsParams) {
	a.ticketPage(w, r, false, params.Before, params.Status)
}

func (a *API) AdminListTickets(w http.ResponseWriter, r *http.Request, params contract.AdminListTicketsParams) {
	a.ticketPage(w, r, true, params.Before, params.Status)
}

func (a *API) ticketPage(w http.ResponseWriter, r *http.Request, staff bool, before, status *string) {
	var args []any
	bind := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	scope := "TRUE"
	pending := "'waiting_staff'"
	if !staff {
		scope = "owner_id=" + bind(viewer(r).ID)
		pending = "'waiting_user'"
	}
	where := scope
	if status != nil {
		switch *status {
		case "waiting_user", "waiting_staff", "closed":
			where += " AND status=" + bind(*status)
		default:
			fail(w, commerce.ErrInvalid)
			return
		}
	}
	if before != nil {
		cursor := positiveDecimal(*before, math.MaxInt64)
		if cursor == 0 {
			fail(w, commerce.ErrInvalid)
			return
		}
		where += " AND latest_id<" + bind(cursor)
	}
	// Keep the waiting badge independent of pagination and status filters.
	// Both parts of this statement apply the same ownership constraint.
	query := `WITH page AS (
    SELECT id,subject,resource_type,resource_id,status,revision,latest_id,created_at,updated_at
    FROM tickets WHERE ` + where + " ORDER BY latest_id DESC LIMIT " + strconv.Itoa(ticketPageSize+1) + `
  ), counts AS (
    SELECT COUNT(*) AS waiting FROM tickets WHERE ` + scope + " AND status=" + pending + `
  ) SELECT c.waiting,p.id,p.subject,p.resource_type,p.resource_id,p.status,p.revision,p.latest_id,p.created_at,p.updated_at
    FROM counts c LEFT JOIN page p ON TRUE ORDER BY p.latest_id DESC`
	rows, err := a.pool.QueryContext(r.Context(), query, args...)
	if err != nil {
		fail(w, err)
		return
	}
	defer rows.Close()
	out := contract.TicketPage{Items: make([]contract.Ticket, 0, ticketPageSize)}
	var last int64
	for rows.Next() {
		var id, subject, resource, resourceID, state sql.NullString
		var version, sequence sql.NullInt64
		var created, updated sql.NullTime
		if err = rows.Scan(&out.WaitingCount, &id, &subject, &resource, &resourceID, &state, &version, &sequence, &created, &updated); err != nil {
			fail(w, err)
			return
		}
		if !id.Valid {
			continue
		}
		if len(out.Items) == ticketPageSize {
			out.NextBefore = decimal(last)
			break
		}
		out.Items = append(out.Items, contract.Ticket{
			ID: id.String, Subject: subject.String, ResourceType: resource.String, ResourceID: resourceID.String,
			Status: state.String, Revision: int(version.Int64), CreatedAt: date(created.Time), UpdatedAt: date(updated.Time),
		})
		last = sequence.Int64
	}
	respond(w, out, rows.Err())
}

func (a *API) GetTicket(w http.ResponseWriter, r *http.Request, id string) {
	a.ticketDetail(w, r, id, false)
}
func (a *API) AdminGetTicket(w http.ResponseWriter, r *http.Request, id string) {
	a.ticketDetail(w, r, id, true)
}

func (a *API) ticketDetail(w http.ResponseWriter, r *http.Request, id string, staff bool) {
	if !utf8.ValidString(id) || strings.ContainsRune(id, 0) {
		fail(w, sql.ErrNoRows)
		return
	}
	// The message thread and its revision must come from one snapshot.
	query := `SELECT t.id,t.subject,t.resource_type,t.resource_id,t.status,t.revision,t.created_at,t.updated_at,
     m.kind,m.staff,m.body,m.created_at,m.revision
     FROM tickets t JOIN ticket_messages m ON m.ticket_id=t.id WHERE t.id=$1`
	args := []any{id}
	if !staff {
		query += " AND t.owner_id=$2"
		args = append(args, viewer(r).ID)
	}
	rows, err := a.pool.QueryContext(r.Context(), query+" ORDER BY m.revision", args...)
	if err != nil {
		fail(w, err)
		return
	}
	defer rows.Close()
	var out contract.TicketDetail
	t := &out.Ticket
	var created, updated time.Time
	for rows.Next() {
		var m contract.TicketMessage
		var sent time.Time
		if err = rows.Scan(&t.ID, &t.Subject, &t.ResourceType, &t.ResourceID, &t.Status, &t.Revision, &created, &updated,
			&m.Kind, &m.Staff, &m.Body, &sent, &m.Revision); err != nil {
			fail(w, err)
			return
		}
		m.CreatedAt = date(sent)
		out.Messages = append(out.Messages, m)
	}
	if err = rows.Err(); err != nil {
		fail(w, err)
		return
	}
	if len(out.Messages) == 0 {
		fail(w, sql.ErrNoRows)
		return
	}
	t.CreatedAt, t.UpdatedAt = date(created), date(updated)
	respond(w, out, nil)
}

func ticketError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, tickets.ErrInvalid):
		problem(w, 400, "invalid_ticket", "请检查工单标题、正文和关联记录")
	case errors.Is(err, tickets.ErrSensitive):
		problem(w, 400, "sensitive_ticket", "请移除订阅链接、密码和其他私密凭据后再提交")
	case errors.Is(err, tickets.ErrConflict):
		problem(w, 409, "ticket_conflict", "工单状态或请求内容已变更，请刷新后核对再提交")
	default:
		fail(w, err)
	}
}

func (a *API) CreateTicket(w http.ResponseWriter, r *http.Request) {
	var body contract.TicketInput
	if !readJSON(w, r, &body) {
		return
	}
	if body.ResourceID == nil {
		ticketError(w, tickets.ErrInvalid)
		return
	}
	id, err := tickets.Create(r.Context(), a.pool, viewer(r).ID, tickets.NewTicket{
		Subject: body.Subject, Body: body.Body, ResourceType: body.ResourceType, ResourceID: *body.ResourceID, RequestID: body.RequestID,
	})
	if err != nil {
		ticketError(w, err)
		return
	}
	a.ticketDetail(w, r, id, false)
}

func (a *API) ReplyTicket(w http.ResponseWriter, r *http.Request, id string) {
	a.replyTicket(w, r, id, false)
}
func (a *API) AdminReplyTicket(w http.ResponseWriter, r *http.Request, id string) {
	a.replyTicket(w, r, id, true)
}

func (a *API) replyTicket(w http.ResponseWriter, r *http.Request, id string, staff bool) {
	var body contract.TicketReply
	if !readJSON(w, r, &body) {
		return
	}
	if body.Close == nil {
		ticketError(w, tickets.ErrInvalid)
		return
	}
	err := tickets.Respond(r.Context(), a.pool, viewer(r).ID, staff, id, tickets.Reply{
		Body: body.Body, RequestID: body.RequestID, Revision: body.Revision, Close: *body.Close,
	})
	if err != nil {
		ticketError(w, err)
		return
	}
	a.ticketDetail(w, r, id, staff)
}
