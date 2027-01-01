// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"database/sql"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
)

// Use one database snapshot. Only credited receipts count towards revenue,
// even when an order has extra receipts awaiting manual reconciliation.
func (a *API) AdminOverview(w http.ResponseWriter, r *http.Request) {
	out := contract.AdminOverview{Database: a.pool.DriverName()}
	err := a.pool.QueryRowContext(r.Context(), `
        SELECT (SELECT COUNT(*) FROM users WHERE role='user'),
               (SELECT COUNT(*) FROM users WHERE role='user' AND disabled_at IS NOT NULL),
               (SELECT COUNT(*) FROM orders),
               (SELECT COUNT(*) FROM orders WHERE (status IN ('failed','partial')
                    AND NOT EXISTS (SELECT 1 FROM order_refunds f WHERE f.order_id=orders.id AND f.state NOT IN ('rejected','failed')))
                    OR review_pending>0
                    OR EXISTS (SELECT 1 FROM order_refunds f WHERE f.order_id=orders.id AND f.state IN ('requested','attention'))
                    OR (status='review' AND review_returned=0)
                    OR (paid_at IS NULL AND granted_at IS NULL AND NOT legacy_payment
                        AND review_returned=0 AND subscription_id IS NULL AND EXISTS (
                            SELECT 1 FROM payment_checks c WHERE c.order_id=orders.id AND c.state='attention'
                            AND (EXISTS (SELECT 1 FROM alipay_attempts a WHERE a.order_id=c.order_id)
                              OR EXISTS (SELECT 1 FROM stripe_attempts s WHERE s.order_id=c.order_id AND s.session_id<>''))))),
               (SELECT COUNT(*) FROM plans WHERE active),
               (SELECT COUNT(*) FROM subscriptions s JOIN users u ON u.id=s.owner_id
                WHERE u.disabled_at IS NULL AND NOT s.paused AND s.expires_at > $1
                  AND s.used_bytes < s.quota_bytes AND s.delivered_version=s.version),
               COUNT(*), CAST(COALESCE(SUM(e.amount_minor),0) AS TEXT),
               (SELECT COUNT(*) FROM order_refunds WHERE live AND state='refunded'),
               (SELECT CAST(COALESCE(SUM(amount_minor),0) AS TEXT) FROM order_refunds WHERE live AND state='refunded')
        FROM payment_events e JOIN orders o ON o.id=e.order_id
        WHERE e.result='applied' AND e.currency='CNY' AND NOT o.legacy_payment AND o.granted_at IS NULL
          AND NOT EXISTS (SELECT 1 FROM payment_sources p WHERE p.order_id=o.id AND p.sandbox)`, time.Now().UTC()).
		Scan(&out.Users, &out.DisabledUsers, &out.Orders, &out.AttentionOrders, &out.ActivePlans,
			&out.ActiveSubscriptions, &out.PaidOrders, &out.RevenueMinor, &out.RefundCount, &out.RefundedMinor)
	respond(w, out, err)
}

func adminList[T any](w http.ResponseWriter, r *http.Request, pool *sql.DB, query string, scan func(*sql.Rows) (T, error)) {
	rows, err := pool.QueryContext(r.Context(), query)
	if err != nil {
		fail(w, err)
		return
	}
	defer rows.Close()
	out := make([]T, 0)
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			fail(w, err)
			return
		}
		out = append(out, item)
	}
	respond(w, out, rows.Err())
}

func (a *API) AdminUsers(w http.ResponseWriter, r *http.Request) {
	adminList(w, r, a.pool.DB, `
        SELECT u.id, u.email, CASE WHEN u.role='user' AND u.support_enabled THEN 'support' ELSE u.role END,
               u.support_revision, u.created_at, u.disabled_at,
               (SELECT COUNT(*) FROM orders WHERE owner_id=u.id),
               (SELECT COUNT(*) FROM subscriptions WHERE owner_id=u.id)
        FROM users u ORDER BY u.created_at DESC, u.id`, func(rows *sql.Rows) (contract.AdminUser, error) {
		var u contract.AdminUser
		var created time.Time
		var disabled sql.NullTime
		err := rows.Scan(&u.ID, &u.Email, &u.Role, &u.SupportRevision, &created, &disabled, &u.Orders, &u.Subscriptions)
		u.CreatedAt, u.DisabledAt = date(created), date(disabled.Time)
		return u, err
	})
}

func (a *API) DisableUser(w http.ResponseWriter, r *http.Request, id string) {
	a.setDisabled(w, r, id, true)
}

func (a *API) EnableUser(w http.ResponseWriter, r *http.Request, id string) {
	a.setDisabled(w, r, id, false)
}

func adminReason(w http.ResponseWriter, raw string) string {
	why := strings.TrimSpace(raw)
	if n := utf8.RuneCountInString(why); n < 2 || n > 300 || strings.ContainsRune(why, 0) {
		problem(w, 400, "reason", "请填写 2 至 300 字的操作原因")
		return ""
	}
	return why
}

func (a *API) setDisabled(w http.ResponseWriter, r *http.Request, id string, disabled bool) {
	var body contract.Reason
	if !readJSON(w, r, &body) {
		return
	}
	why := adminReason(w, body.Reason)
	if why == "" {
		return
	}
	uid, err := uuid.Parse(id)
	if err != nil || uid.String() != id {
		fail(w, commerce.ErrInvalid)
		return
	}
	// Both databases revoke all sessions on disabled_at changes via a trigger.
	// The role and state predicates also protect against concurrent changes.
	stmt := "UPDATE users SET disabled_at=NULL WHERE id=$1 AND role='user' AND disabled_at IS NOT NULL"
	action := "user.enabled"
	if disabled {
		stmt = `UPDATE users SET disabled_at=CURRENT_TIMESTAMP,
    support_enabled=false,support_revision=support_revision+1
    WHERE id=$1 AND role='user' AND disabled_at IS NULL`
		action = "user.disabled"
	}
	err = a.pool.InTx(r.Context(), func(tx *sql.Tx) error {
		result, err := tx.ExecContext(r.Context(), stmt, id)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return commerce.ErrConflict
		}
		if err := commerce.RequestOwnerSync(r.Context(), tx, id); err != nil {
			return err
		}
		return adminLog(r, tx, id, action, why)
	})
	respond(w, contract.Message{Message: "账号状态已更新"}, err)
}

func adminLog(r *http.Request, tx *sql.Tx, subject, action, detail string) error {
	_, err := tx.ExecContext(r.Context(),
		"INSERT INTO audit_log(actor_id,subject,action,detail) VALUES($1,$2,$3,$4)",
		viewer(r).ID, subject, action, detail)
	return err
}
