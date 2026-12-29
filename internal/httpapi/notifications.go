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

	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
)

const unreadTotal = "SELECT COUNT(*) FROM notifications WHERE owner_id=$1 AND read_at IS NULL"
const inboxPageSize = 20

func (a *API) UnreadNotifications(w http.ResponseWriter, r *http.Request) {
	var out contract.UnreadCount
	err := a.pool.QueryRowContext(r.Context(), unreadTotal, viewer(r).ID).Scan(&out.UnreadCount)
	respond(w, out, err)
}

func (a *API) ListNotifications(w http.ResponseWriter, r *http.Request, params contract.ListNotificationsParams) {
	owner := viewer(r).ID
	args := []any{owner}
	where := "owner_id=$1"
	if params.Before != nil {
		id := positiveDecimal(*params.Before, math.MaxInt64)
		if id == 0 {
			fail(w, commerce.ErrInvalid)
			return
		}
		where += " AND id<$2"
		args = append(args, id)
	}
	if params.Unread != nil && *params.Unread {
		where += " AND read_at IS NULL"
	}
	// A single statement gives the same snapshot to the badge and the page,
	// including on an empty page. Fetch one extra row to detect the next page.
	rows, err := a.pool.QueryContext(r.Context(), `WITH page AS (
    SELECT id,kind,resource_id,label,created_at,read_at FROM notifications WHERE `+where+
		" ORDER BY id DESC LIMIT "+strconv.Itoa(inboxPageSize+1)+`)
    SELECT n.total,p.id,p.kind,p.resource_id,p.label,p.created_at,p.read_at
    FROM (SELECT (`+unreadTotal+`) AS total) n LEFT JOIN page p ON true ORDER BY p.id DESC`, args...)
	if err != nil {
		fail(w, err)
		return
	}
	defer rows.Close()
	out := contract.NotificationPage{Items: make([]contract.Notification, 0, inboxPageSize)}
	for rows.Next() {
		var id sql.NullInt64
		var kind, resource, label sql.NullString
		var created, read sql.NullTime
		if err = rows.Scan(&out.UnreadCount, &id, &kind, &resource, &label, &created, &read); err != nil {
			fail(w, err)
			return
		}
		if !id.Valid {
			continue
		}
		if len(out.Items) == inboxPageSize {
			out.NextBefore = out.Items[len(out.Items)-1].ID
			break
		}
		out.Items = append(out.Items, contract.Notification{ID: decimal(id.Int64), Kind: kind.String,
			ResourceID: resource.String, Label: label.String, CreatedAt: date(created.Time), Read: read.Valid})
	}
	respond(w, out, rows.Err())
}

func (a *API) ReadNotification(w http.ResponseWriter, r *http.Request, id string) {
	a.readNotifications(w, r, id, false)
}

func (a *API) ReadAllNotifications(w http.ResponseWriter, r *http.Request) {
	var input contract.ReadAllInput
	if !readJSON(w, r, &input) {
		return
	}
	a.readNotifications(w, r, input.ThroughID, true)
}

func (a *API) readNotifications(w http.ResponseWriter, r *http.Request, raw string, all bool) {
	id := positiveDecimal(raw, math.MaxInt64)
	if id == 0 {
		fail(w, commerce.ErrInvalid)
		return
	}
	ctx, owner := r.Context(), viewer(r).ID
	err := a.pool.InTx(ctx, func(tx *sql.Tx) error {
		// The upper bound must be an actual item visible to this user.
		var owned int
		if err := tx.QueryRowContext(ctx, "SELECT 1 FROM notifications WHERE owner_id=$1 AND id=$2", owner, id).Scan(&owned); err != nil {
			return err
		}
		predicate := "id=$2"
		if all {
			predicate = "id<=$2"
		}
		_, err := tx.ExecContext(ctx, "UPDATE notifications SET read_at=CURRENT_TIMESTAMP WHERE owner_id=$1 AND read_at IS NULL AND "+predicate, owner, id)
		return err
	})
	respond(w, contract.Message{Message: "已标记为已读"}, err)
}
