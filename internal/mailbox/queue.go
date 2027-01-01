// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package mailbox

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/auth"
	"subkite.local/subscriptions/internal/reminders"
	"subkite.local/subscriptions/internal/secretbox"
	"subkite.local/subscriptions/internal/store"
)

// Sender separates outbound SMTP from the transactional queue.
type Sender interface {
	Send(context.Context, store.SiteSetting, []byte, string, string, string) error
}

type Queue struct {
	pool   *db.DB
	key    []byte
	sender Sender
}

func New(pool *db.DB, key []byte, sender Sender) *Queue {
	return &Queue{pool: pool, key: key, sender: sender}
}

// Freeze the message at enqueue time. Never deliver queued codes to a
// different relay or store the SMTP password in a second place.
type message struct {
	To, Code, Subject, Body string
	EventID                 string
	Route                   [32]byte
}

func route(s store.SiteSetting) [32]byte {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%d\x00%s\x00%s\x00%s\x00", s.SmtpHost, s.SmtpPort, s.SmtpTlsMode, s.SmtpUsername, s.SmtpFromAddress)
	h.Write(s.SmtpPassword)
	return [32]byte(h.Sum(nil))
}

func masked(address string) string {
	i := strings.LastIndexByte(address, '@')
	if i < 2 {
		return "***"
	}
	first, n := utf8.DecodeRuneInString(address[:i])
	if n >= i {
		return "***" + address[i:]
	}
	return string(first) + "***" + address[i:]
}

func aad(id, kind string, expires int64) []byte {
	return []byte(fmt.Sprintf("%s\x00%s\x00%d", id, kind, expires))
}

// Enqueue is called inside the code issuance or administrator audit transaction.
func (q *Queue) Enqueue(ctx context.Context, tx *sql.Tx, to, kind, code string, expires int64) error {
	return q.enqueue(ctx, tx, to, kind, code, expires, "")
}

// PromoteOne consumes a durable business event. A competing worker can win
// the conditional update, but a failed enqueue rolls back the claim. Skip
// obsolete reminders without creating an outgoing message.
func (q *Queue) PromoteOne(ctx context.Context) (bool, error) {
	var id string
	err := q.pool.QueryRowContext(ctx, `SELECT id FROM reminder_events
		WHERE mail_pending ORDER BY created_at,id LIMIT 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	claimed := false
	err = q.pool.InTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE reminder_events SET mail_pending=false WHERE id=$1 AND mail_pending", id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		claimed = true
		notice, ok, err := reminders.Current(ctx, tx, id, time.Now().UTC())
		if err != nil || !ok {
			return err
		}
		err = q.enqueue(ctx, tx, notice.To, notice.Kind, notice.Detail, notice.Expires, id)
		if errors.Is(err, auth.ErrEmailDisabled) {
			return nil
		}
		return err
	})
	return claimed && err == nil, err
}

func (q *Queue) enqueue(ctx context.Context, tx *sql.Tx, to, kind, value string, expires int64, eventID string) error {
	if reminderKind(kind) != (eventID != "") {
		return errors.New("invalid reminder source")
	}
	site, err := store.New(tx).SystemSettings(ctx)
	if err != nil {
		return err
	}
	if !site.SmtpEnabled {
		return auth.ErrEmailDisabled
	}
	tmpl, _, err := LoadTemplate(ctx, tx, kind)
	if err != nil {
		return err
	}
	subject, body, err := Render(tmpl, site.SiteName, value)
	if err != nil {
		return err
	}
	box, err := secretbox.New(q.key, "mail-outbox")
	if err != nil {
		return err
	}
	m := message{To: to, Subject: subject, Body: body, EventID: eventID, Route: route(site)}
	if eventID == "" {
		m.Code = value
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	defer clear(raw)
	id := uuid.NewString()
	payload := box.Seal(nil, nil, raw, aad(id, kind, expires))
	now := time.Now()
	_, err = tx.ExecContext(ctx, `INSERT INTO mail_deliveries
		(id,kind,recipient,payload,created_at,updated_at,expires_at,next_at)
		VALUES ($1,$2,$3,$4,$5,$5,$6,$7)`, id, kind, masked(to), payload, now.UnixMilli(), expires, now.Unix())
	return err
}

type delivery struct {
	id, kind string
	payload  []byte
	expires  int64
	attempt  int
}

// A short lease survives a worker crash. The attempt number fences a late
// completion. SMTP has a 15s deadline and no transaction spans network I/O.
func (q *Queue) claim(ctx context.Context) (delivery, error) {
	var d delivery
	now := time.Now()
	err := q.pool.QueryRowContext(ctx, `SELECT id FROM mail_deliveries
		WHERE status IN ('pending','sending') AND next_at<=$1 AND attempts<3
		ORDER BY CASE WHEN kind IN ('register','reset','verify') THEN 0 ELSE 1 END,
		next_at,created_at,id LIMIT 1`, now.Unix()).Scan(&d.id)
	if err != nil {
		return d, err
	}
	err = q.pool.QueryRowContext(ctx, `UPDATE mail_deliveries SET status='sending',
		attempts=attempts+1,next_at=$2,updated_at=$3
		WHERE id=$1 AND status IN ('pending','sending') AND next_at<=$4 AND attempts<3
		RETURNING kind,payload,expires_at,attempts`, d.id, now.Unix()+60, now.UnixMilli(), now.Unix()).
		Scan(&d.kind, &d.payload, &d.expires, &d.attempt)
	return d, err
}

func (q *Queue) deliver(ctx context.Context, d delivery) (string, string) {
	if d.expires <= time.Now().Unix() {
		return "cancelled", "expired"
	}
	box, err := secretbox.New(q.key, "mail-outbox")
	if err != nil {
		return "failed", "smtp_config"
	}
	raw, err := box.Open(nil, nil, d.payload, aad(d.id, d.kind, d.expires))
	if err != nil {
		return "failed", "smtp_config"
	}
	defer clear(raw)
	var m message
	if json.Unmarshal(raw, &m) != nil {
		return "failed", "smtp_config"
	}
	site, err := store.New(q.pool).SystemSettings(ctx)
	if err != nil {
		return "pending", "smtp_unknown"
	}
	if !site.SmtpEnabled || m.Route != route(site) {
		return "cancelled", "settings_changed"
	}
	if reminderKind(d.kind) {
		// Recheck preferences, ownership and the original threshold on every
		// attempt. A changed email address must never redirect an old message.
		notice, ok, err := reminders.Current(ctx, q.pool, m.EventID, time.Now().UTC())
		if err != nil {
			return "pending", "smtp_unknown"
		}
		if !ok || notice.To != m.To || notice.Kind != d.kind || notice.Expires != d.expires {
			return "cancelled", "superseded"
		}
	} else if d.kind != "test" {
		ok, err := auth.CodeCurrent(ctx, q.pool, q.key, m.To, d.kind, m.Code, d.expires)
		if err != nil {
			return "pending", "smtp_unknown"
		}
		if !ok {
			return "cancelled", "superseded"
		}
	}
	err = q.sender.Send(ctx, site, q.key, m.To, m.Subject, m.Body)
	if err == nil {
		return "sent", ""
	}
	if Retryable(err) || ctx.Err() != nil {
		return "pending", ErrorCode(err)
	}
	return "failed", ErrorCode(err)
}

// ProcessOne handles at most one due message. Only the masked address,
// fixed error code and timestamps survive a terminal delivery.
func (q *Queue) ProcessOne(ctx context.Context) (bool, error) {
	// Include database waits in the budget, leaving time to acknowledge the
	// result before another worker can reclaim this attempt.
	ctx, stop := context.WithTimeout(ctx, 40*time.Second)
	defer stop()
	d, err := q.claim(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	status, code := q.deliver(ctx, d)
	now := time.Now()
	next := now.Unix()
	if status == "pending" {
		if d.attempt >= 3 {
			status = "failed"
		} else {
			next += []int64{15, 60}[d.attempt-1]
			if next >= d.expires {
				status, code = "cancelled", "expired"
			}
		}
	}
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	_, err = q.pool.ExecContext(finish, `UPDATE mail_deliveries SET status=$1,error_code=$2,
		payload=CASE WHEN $1='pending' THEN payload ELSE NULL END,next_at=$3,updated_at=$4
		WHERE id=$5 AND status='sending' AND attempts=$6`, status, code, next, now.UnixMilli(), d.id, d.attempt)
	return true, err
}

func (q *Queue) cleanup(ctx context.Context, now time.Time) error {
	return q.pool.InTx(ctx, func(tx *sql.Tx) error {
		for _, query := range []string{
			"DELETE FROM auth_mail_limits WHERE expires_at<=$1",
			"DELETE FROM auth_email_codes WHERE expires_at<=$1",
		} {
			if _, err := tx.ExecContext(ctx, query, now.Unix()); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE mail_deliveries SET status='failed',error_code='smtp_unknown',
			payload=NULL,updated_at=$1 WHERE status='sending' AND attempts=3 AND next_at<=$2`,
			now.UnixMilli(), now.Unix()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM mail_deliveries WHERE payload IS NULL AND created_at<$1",
			now.Add(-30*24*time.Hour).UnixMilli())
		return err
	})
}

// Run is started only by the worker or all-in-one process.
func (q *Queue) Run(ctx context.Context) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	var sweep time.Time
	for ctx.Err() == nil {
		if now := time.Now(); !now.Before(sweep) {
			if q.cleanup(ctx, now) != nil && ctx.Err() == nil {
				slog.Warn("mail cleanup deferred")
			}
			sweep = now.Add(time.Minute)
		}
		promoted, promotionErr := q.PromoteOne(ctx)
		if promotionErr != nil && ctx.Err() == nil {
			slog.Warn("mail reminder promotion deferred")
		}
		ok, err := q.ProcessOne(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Warn("mail queue unavailable")
		}
		if (ok || promoted) && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
