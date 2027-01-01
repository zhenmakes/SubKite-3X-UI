// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"subkite.local/subscriptions/internal/inbox"
	"subkite.local/subscriptions/internal/reminders"
	"subkite.local/subscriptions/internal/store"
)

// PaymentChannel is selected by the server. Verify must authenticate the
// original payload and check merchant, environment and successful settlement
// before returning a channel-scoped transaction ID.
type PaymentChannel interface {
	Verify(context.Context, []byte, http.Header) (Receipt, error)
}

type Receipt struct {
	Transaction string
	Order       string
	Amount      int64 // positive minor units
	Currency    string
	// Set only by the provider-specific verification paths. A generic
	// receipt must not authorize creating a real subscription.
	provider string
	live     bool
}

// Receive verifies a raw receipt before entering the accounting transaction.
func (s *Service) Receive(ctx context.Context, channel PaymentChannel, raw []byte, header http.Header) (o store.Order, err error) {
	if channel == nil {
		return o, ErrDisabled
	}
	event, err := channel.Verify(ctx, raw, header)
	if err != nil {
		return o, err
	}
	return s.applyVerified(ctx, event)
}

// applyVerified is shared by signed notifications and authenticated queries.
// No caller can supply an unverified receipt via a browser endpoint.
func (s *Service) applyVerified(ctx context.Context, event Receipt) (o store.Order, err error) {
	if event.Amount <= 0 || strings.TrimSpace(event.Order) == "" || strings.TrimSpace(event.Transaction) == "" ||
		len(event.Transaction) > 160 || strings.TrimSpace(event.Currency) == "" {
		return o, ErrInvalid
	}
	err = s.pool.InTx(ctx, func(tx *sql.Tx) error {
		q := s.locked(tx)
		var e error
		o, e = q.LockOrder(ctx, event.Order)
		if e != nil {
			return e
		}
		if o.LegacyPayment {
			return ErrDisabled
		}
		var original, ccy string
		var originalAmount int64
		e = tx.QueryRowContext(ctx, "SELECT order_id,amount_minor,currency FROM payment_events WHERE transaction_id=$1", event.Transaction).Scan(&original, &originalAmount, &ccy)
		if e == nil {
			if original != o.ID || originalAmount != event.Amount || ccy != event.Currency {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if o.AutoDelivery {
			payment, err := q.OrderPayment(ctx, o.ID)
			if err != nil {
				return err
			}
			if !event.live || !payment.PaymentLive || payment.Provider == "" || payment.Provider != event.provider || payment.TargetEnvironment == "sandbox" {
				return ErrDisabled
			}
		}
		code := receiptReviewCode(o, OrderStatus(o, time.Now()), event.Currency, event.Amount)
		var expiry sql.NullTime
		var selected []endpoint
		if code == "" {
			if o.XuiDelivery && !o.AutoDelivery {
				return ErrDisabled
			}
			expiry, e = s.increaseExpiry(ctx, tx, q, o)
			if errors.Is(e, ErrDisabled) {
				code = "target"
			} else if e != nil {
				return e
			}
			if code == "" && o.AutoDelivery {
				selected, e = s.paidTargets(ctx, tx, o)
				if e != nil {
					return e
				}
			}
		}
		result := "applied"
		if code != "" {
			result = "review"
		}
		tag, e := tx.ExecContext(ctx, `INSERT INTO payment_events(transaction_id,order_id,amount_minor,currency,result)
			VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, event.Transaction, o.ID, event.Amount, event.Currency, result)
		if e != nil {
			return e
		}
		affected, e := tag.RowsAffected()
		if e != nil {
			return e
		}
		if affected != 1 {
			return ErrConflict
		}
		// The same transaction retires the job for manual checks, signed
		// callbacks and background queries, including receipts sent to review.
		if _, e = tx.ExecContext(ctx, "UPDATE payment_checks SET state='settled',next_at=0 WHERE order_id=$1", o.ID); e != nil {
			return e
		}
		if code != "" {
			if e = inbox.Add(ctx, tx, o.OwnerID, "payment.review", o.ID, o.PlanName); e != nil {
				return e
			}
			if e = openPaymentReview(ctx, tx, o.ID, event.Transaction, code); e != nil {
				return e
			}
		} else {
			if _, e = tx.ExecContext(ctx, "UPDATE orders SET paid_at=CURRENT_TIMESTAMP WHERE id=$1", o.ID); e != nil {
				return e
			}
			if e = s.fulfill(ctx, tx, o, expiry, selected); e != nil {
				return e
			}
			if e = reminders.Emit(ctx, tx, o.OwnerID, "payment.applied", o.ID, o.PlanName, "", time.Now()); e != nil {
				return e
			}
			if e = audit(ctx, tx, "", o.ID, "payment.applied", o.Kind); e != nil {
				return e
			}
		}
		o, e = q.FindOrder(ctx, o.ID)
		return e
	})
	return
}
