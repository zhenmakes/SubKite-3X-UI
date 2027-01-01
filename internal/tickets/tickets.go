// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

// Package tickets records support conversations and their state transitions.
package tickets

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/reminders"
)

var (
	ErrInvalid   = errors.New("tickets: invalid input")
	ErrSensitive = errors.New("tickets: remove private credentials or subscription links")
	ErrConflict  = errors.New("tickets: stale or conflicting request")
)

type NewTicket struct {
	Subject, Body, ResourceType, ResourceID, RequestID string
}

type Reply struct {
	Body, RequestID string
	Revision        int
	Close           bool
}

// Reject common pasted credentials before persisting any part of the request.
// These patterns are a guard against accidental disclosure, not a guarantee.
var sensitive = regexp.MustCompile(`(?i)/(?:sub|mihomo)/` +
	`|\b(?:vless|vmess|trojan|ss|ssr|hysteria2?|hy2|tuic|wireguard)://` +
	`|\b[a-z][a-z0-9+.-]*://[^\s/@?#]*:[^\s/@?#]+@` +
	`|-{2,}\s*BEGIN\s+(?:[A-Z0-9]+\s+)*PRIVATE\s+KEY(?:\s+BLOCK)?\s*-{2,}` +
	`|\bBearer\s+\S` +
	`|(?:\b(?:(?:current|new|old|db|smtp)[ _-]?)?(?:password|passwd|pwd|passphrase|private[ _-]?key|api[ _-]?key|access[ _-]?token|token)\b` +
	`|密码|口令|私钥|密钥)["']?\s*[:=：＝]\s*\S` +
	`|(?:密码|口令|私钥|密钥)\s*[是为]\s*[^\s什何?？]` +
	`|\bpassword\s+is\s+\S`)

func hasSensitive(value string) bool {
	if sensitive.MatchString(value) {
		return true
	}
	decoded, err := url.PathUnescape(value)
	return err == nil && decoded != value && sensitive.MatchString(decoded)
}

func validateText(value string, limit int, multiline bool) error {
	if n := utf8.RuneCountInString(value); n < 2 || n > limit || !utf8.ValidString(value) {
		return ErrInvalid
	}
	for _, r := range value {
		if !unicode.IsGraphic(r) && !(multiline && r == '\n') {
			return ErrInvalid
		}
	}
	if hasSensitive(value) {
		return ErrSensitive
	}
	return nil
}

func normalizeMessage(body, requestID string) (string, error) {
	if len(requestID) < 8 || len(requestID) > 128 || strings.TrimSpace(requestID) == "" {
		return "", ErrInvalid
	}
	for _, r := range requestID {
		if r < ' ' || r > '~' {
			return "", ErrInvalid
		}
	}
	if hasSensitive(requestID) {
		return "", ErrSensitive
	}
	body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	return body, validateText(body, 2000, true)
}

// Serialize request IDs per actor before locking a ticket. NO KEY UPDATE
// keeps the owner's row compatible with a concurrent notification FK check.
func lockActor(ctx context.Context, pool *db.DB, tx *sql.Tx, actor string, staff bool) error {
	var role string
	var support bool
	err := tx.QueryRowContext(ctx, pool.ForNoKeyUpdate(
		"SELECT role,support_enabled FROM users WHERE id=$1 AND disabled_at IS NULL"), actor).Scan(&role, &support)
	if err == nil && staff && role != "admin" && !support {
		return sql.ErrNoRows
	}
	return err
}

func resourceQuery(input NewTicket) (string, error) {
	if input.ResourceType == "none" && input.ResourceID == "" {
		return "", nil
	}
	if strings.TrimSpace(input.ResourceID) == "" || !utf8.ValidString(input.ResourceID) || strings.ContainsRune(input.ResourceID, 0) {
		return "", ErrInvalid
	}
	switch input.ResourceType {
	case "order":
		return "SELECT 1 FROM orders WHERE id=$1 AND owner_id=$2", nil
	case "subscription":
		return "SELECT 1 FROM subscriptions WHERE id=$1 AND owner_id=$2", nil
	default:
		return "", ErrInvalid
	}
}

type message struct {
	actor, requestID, ticketID, kind, body string
	staff                                  bool
	revision                               int
}

func (m message) previous(ctx context.Context, tx *sql.Tx) (message, error) {
	old := message{actor: m.actor, requestID: m.requestID}
	err := tx.QueryRowContext(ctx, `SELECT ticket_id,kind,body,staff,revision FROM ticket_messages
		WHERE actor_id=$1 AND request_id=$2`, m.actor, m.requestID).
		Scan(&old.ticketID, &old.kind, &old.body, &old.staff, &old.revision)
	return old, err
}

func Create(ctx context.Context, pool *db.DB, actor string, input NewTicket) (string, error) {
	input.Subject = strings.TrimSpace(input.Subject)
	if err := validateText(input.Subject, 80, false); err != nil {
		return "", err
	}
	body, err := normalizeMessage(input.Body, input.RequestID)
	if err != nil {
		return "", err
	}
	resource, err := resourceQuery(input)
	if err != nil {
		return "", err
	}
	m := message{actor: actor, requestID: input.RequestID, kind: "created", body: body, revision: 1}
	err = pool.InTx(ctx, func(tx *sql.Tx) error {
		if err := lockActor(ctx, pool, tx, actor, false); err != nil {
			return err
		}
		old, err := m.previous(ctx, tx)
		if err == nil {
			m.ticketID = old.ticketID
			if m != old {
				return ErrConflict
			}
			var subject, resourceType, resourceID string
			err = tx.QueryRowContext(ctx, `SELECT subject,resource_type,resource_id FROM tickets
				WHERE id=$1 AND owner_id=$2`, m.ticketID, actor).Scan(&subject, &resourceType, &resourceID)
			if err != nil {
				return err
			}
			if subject != input.Subject || resourceType != input.ResourceType || resourceID != input.ResourceID {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if resource != "" {
			var owned int
			if err := tx.QueryRowContext(ctx, resource, input.ResourceID, actor).Scan(&owned); err != nil {
				return err
			}
		}
		m.ticketID = uuid.NewString()
		_, err = tx.ExecContext(ctx, `INSERT INTO tickets(id,owner_id,subject,resource_type,resource_id,status)
			VALUES ($1,$2,$3,$4,$5,'waiting_staff')`, m.ticketID, actor, input.Subject, input.ResourceType, input.ResourceID)
		if err != nil {
			return err
		}
		return m.save(ctx, tx, actor)
	})
	if err != nil {
		return "", err
	}
	return m.ticketID, nil
}

func Respond(ctx context.Context, pool *db.DB, actor string, staff bool, id string, input Reply) error {
	body, err := normalizeMessage(input.Body, input.RequestID)
	if err != nil {
		return err
	}
	if input.Revision < 1 || input.Revision >= math.MaxInt32 {
		return ErrInvalid
	}
	if id == "" || !utf8.ValidString(id) || strings.ContainsRune(id, 0) {
		return sql.ErrNoRows
	}
	m := message{actor: actor, requestID: input.RequestID, ticketID: id, kind: "replied", body: body,
		staff: staff, revision: input.Revision + 1}
	if input.Close {
		m.kind = "closed"
	}
	return pool.InTx(ctx, func(tx *sql.Tx) error {
		if err := lockActor(ctx, pool, tx, actor, staff); err != nil {
			return err
		}
		var owner, status string
		var revision int
		err := tx.QueryRowContext(ctx, pool.ForUpdate(`SELECT owner_id,status,revision
			FROM tickets WHERE id=$1 AND (owner_id=$2 OR $3)`), id, actor, staff).Scan(&owner, &status, &revision)
		if err != nil {
			return err
		}
		// A replay can arrive after a newer reply or even after closure.
		old, err := m.previous(ctx, tx)
		if err == nil {
			if old != m {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if revision != input.Revision || status == "closed" {
			return ErrConflict
		}
		return m.save(ctx, tx, owner)
	})
}

func (m message) save(ctx context.Context, tx *sql.Tx, owner string) error {
	var latest int64
	err := tx.QueryRowContext(ctx, `INSERT INTO ticket_messages(ticket_id,actor_id,staff,kind,body,request_id,revision)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
		m.ticketID, m.actor, m.staff, m.kind, m.body, m.requestID, m.revision).Scan(&latest)
	if err != nil {
		return err
	}
	status, role := "waiting_staff", "user"
	if m.staff {
		status, role = "waiting_user", "staff"
	}
	if m.kind == "closed" {
		status = "closed"
	}
	_, err = tx.ExecContext(ctx, `UPDATE tickets SET status=$2,revision=$3,latest_id=$4,updated_at=CURRENT_TIMESTAMP
		WHERE id=$1`, m.ticketID, status, m.revision, latest)
	if err != nil {
		return err
	}
	action := "ticket." + m.kind
	if m.staff {
		if err := reminders.Emit(ctx, tx, owner, action, m.ticketID, "我的工单", strconv.FormatInt(latest, 10), time.Now()); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO audit_log(actor_id,subject,action,detail)
		VALUES ($1,$2,$3,$4)`, m.actor, m.ticketID, action, role)
	return err
}
