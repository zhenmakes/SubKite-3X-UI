// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"subkite.local/subscriptions/internal/inbox"
	"subkite.local/subscriptions/internal/store"
)

// Matching transaction IDs are handled before classification. A distinct
// receipt after any previous payment must never grant another entitlement.
func receiptReviewCode(o store.Order, status, currency string, amount int64) string {
	switch {
	case o.PaidAt.Valid || o.GrantedAt.Valid || o.SubscriptionID.Valid:
		return "duplicate"
	case status == "cancelled", status == "expired":
		return status
	case status != "pending":
		return "duplicate"
	case currency != o.Currency:
		return "currency"
	case amount != o.AmountMinor:
		return "amount"
	default:
		return ""
	}
}

// The caller already holds the order lock and has recorded a new event.
func openPaymentReview(ctx context.Context, tx *sql.Tx, order, transaction, code string) error {
	var id int64
	err := tx.QueryRowContext(ctx, `INSERT INTO payment_reviews(transaction_id,order_id,code)
		VALUES ($1,$2,$3) RETURNING id`, transaction, order, code).Scan(&id)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE orders SET review_pending=review_pending+1,
		status=CASE WHEN paid_at IS NULL AND subscription_id IS NULL THEN 'review' ELSE status END,
		paid_at=CASE WHEN granted_at IS NULL THEN COALESCE(paid_at,CURRENT_TIMESTAMP) ELSE paid_at END WHERE id=$1`, order)
	if err != nil {
		return err
	}
	return audit(ctx, tx, "", order, "payment.review", fmt.Sprintf("review=%d %s", id, code))
}

// ReviewPayment records an independently confirmed return of an unapplied receipt. The
// original event, any successful payment and its entitlement are immutable.
func (s *Service) ReviewPayment(ctx context.Context, actor string, id int64, revision int, action, reason string) error {
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); id < 1 || revision < 1 || revision > math.MaxInt32 ||
		n < 2 || n > 300 || !utf8.ValidString(reason) || strings.ContainsRune(reason, 0) {
		return ErrInvalid
	}
	var previous, next string
	switch action {
	case "start":
		previous, next = "open", "checking"
	case "record_return":
		previous, next = "checking", "returned"
	default:
		return ErrInvalid
	}
	return s.pool.InTx(ctx, func(tx *sql.Tx) error {
		// Lock in the same order as receipt ingestion. This first lookup does
		// not lock the review; the update below checks its identity and state.
		var order string
		if err := tx.QueryRowContext(ctx, "SELECT order_id FROM payment_reviews WHERE id=$1", id).Scan(&order); err != nil {
			return err
		}
		o, err := s.locked(tx).LockOrder(ctx, order)
		if err != nil {
			return err
		}
		var admin string
		err = tx.QueryRowContext(ctx, s.pool.ForNoKeyUpdate(
			"SELECT id FROM users WHERE id=$1 AND role='admin' AND disabled_at IS NULL"), actor).Scan(&admin)
		if err != nil {
			return err
		}
		if o.ReviewPending < 1 {
			return ErrConflict
		}
		result, err := tx.ExecContext(ctx, `UPDATE payment_reviews SET state=$1,revision=revision+1,updated_at=CURRENT_TIMESTAMP
			WHERE id=$2 AND order_id=$3 AND revision=$4 AND state=$5
			AND EXISTS (SELECT 1 FROM payment_events e WHERE e.transaction_id=payment_reviews.transaction_id
				AND e.order_id=payment_reviews.order_id AND e.result='review')`, next, id, order, revision, previous)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return ErrConflict
		}
		if next == "returned" {
			_, err = tx.ExecContext(ctx, `UPDATE orders SET review_pending=review_pending-1,
				review_returned=review_returned+1 WHERE id=$1`, order)
			if err != nil {
				return err
			}
			if err = inbox.Add(ctx, tx, o.OwnerID, "payment.returned", o.ID, o.PlanName); err != nil {
				return err
			}
		}
		return audit(ctx, tx, admin, o.ID, "payment."+next, fmt.Sprintf("review=%d %s", id, reason))
	})
}
