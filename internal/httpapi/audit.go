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
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
)

const auditSelect = `SELECT l.id, COALESCE(u.email,''), l.subject, l.action, l.detail, l.created_at
  FROM audit_log l LEFT JOIN users u ON u.id=l.actor_id`
const auditPageSize = 20

func scanAudit(rows *sql.Rows) (contract.AuditEntry, error) {
	var item contract.AuditEntry
	var created time.Time
	err := rows.Scan(&item.ID, &item.Actor, &item.Subject, &item.Action, &item.Detail, &created)
	item.CreatedAt = date(created)
	return item, err
}

func (a *API) AdminAudit(w http.ResponseWriter, r *http.Request) {
	adminList(w, r, a.pool.DB, auditSelect+" ORDER BY l.id DESC LIMIT 100", scanAudit)
}

var auditActionCode = regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$`)
var escapeAuditText = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

func auditText(value string) (string, bool) {
	if !utf8.ValidString(value) || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return "", false
	}
	s := strings.TrimSpace(value)
	return s, utf8.RuneCountInString(s) <= 128
}

func auditSearchSQL(in contract.AuditSearchInput, sqlite bool) (string, []any, error) {
	var args []any
	bind := func(arg any) string {
		args = append(args, arg)
		return "$" + strconv.Itoa(len(args))
	}
	query := auditSelect + " WHERE TRUE"
	if in.Before != nil {
		cursor := positiveDecimal(*in.Before, math.MaxInt64)
		if cursor == 0 {
			return "", nil, commerce.ErrInvalid
		}
		query += " AND l.id<" + bind(cursor)
	}
	if in.Subject != nil {
		subject, ok := auditText(*in.Subject)
		if !ok || subject == "" {
			return "", nil, commerce.ErrInvalid
		}
		query += " AND l.subject=" + bind(subject)
	}
	if in.Action != nil {
		if len(*in.Action) > 64 || !auditActionCode.MatchString(*in.Action) {
			return "", nil, commerce.ErrInvalid
		}
		query += " AND l.action=" + bind(*in.Action)
	}
	var start time.Time
	for i, bound := range []*string{in.From, in.Until} {
		if bound == nil {
			continue
		}
		t, err := time.Parse(time.RFC3339, *bound)
		if err != nil || t.UTC().Year() < 1 || t.UTC().Year() > 9999 {
			return "", nil, commerce.ErrInvalid
		}
		if i == 0 {
			start = t
			query += " AND l.created_at>="
		} else {
			if in.From != nil && !start.Before(t) {
				return "", nil, commerce.ErrInvalid
			}
			query += " AND l.created_at<"
		}
		if sqlite {
			// Audit timestamps come from SQLite CURRENT_TIMESTAMP in UTC.
			// Avoid a zone suffix so exact second boundaries remain inclusive.
			query += bind(t.UTC().Format("2006-01-02 15:04:05.999999999"))
		} else {
			query += bind(t.UTC())
		}
	}
	if in.Query != nil {
		text, ok := auditText(*in.Query)
		if !ok {
			return "", nil, commerce.ErrInvalid
		}
		if text != "" {
			pattern := bind("%" + escapeAuditText.Replace(text) + "%")
			var anyField []string
			for _, col := range []string{"l.action", "l.subject", "l.detail", "u.email"} {
				anyField = append(anyField, "LOWER("+col+") LIKE LOWER("+pattern+") ESCAPE '!'")
			}
			query += " AND (" + strings.Join(anyField, " OR ") + ")"
		}
	}
	return query + " ORDER BY l.id DESC LIMIT " + strconv.Itoa(auditPageSize+1), args, nil
}

func (a *API) SearchAudit(w http.ResponseWriter, r *http.Request) {
	var body contract.AuditSearchInput
	if !readJSON(w, r, &body) {
		return
	}
	query, args, err := auditSearchSQL(body, a.pool.SQLite())
	if err != nil {
		fail(w, err)
		return
	}
	rows, err := a.pool.QueryContext(r.Context(), query, args...)
	if err != nil {
		fail(w, err)
		return
	}
	defer rows.Close()
	page := contract.AuditPage{Items: make([]contract.AuditEntry, 0, auditPageSize)}
	for rows.Next() {
		if len(page.Items) == auditPageSize {
			page.NextBefore = page.Items[auditPageSize-1].ID
			break
		}
		item, err := scanAudit(rows)
		if err != nil {
			fail(w, err)
			return
		}
		page.Items = append(page.Items, item)
	}
	respond(w, page, rows.Err())
}
