// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"

	"subkite.local/subscriptions/internal/inbox"
	"subkite.local/subscriptions/internal/store"
)

// DemoReceipt is the local simulator's wire format. A real channel needs
// its own verification, settlement query and independent reconciliation.
type DemoReceipt struct {
	Merchant    string `json:"merchant"`
	Transaction string `json:"transaction"`
	Order       string `json:"order"`
	Status      string `json:"status"`
	Amount      string `json:"amountMinor"`
	Currency    string `json:"currency"`
}

func sign(key, raw []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(raw)
	return mac.Sum(nil)
}

func (s *Service) Pay(ctx context.Context, id, owner string) (store.Order, error) {
	o, err := store.New(s.pool).OwnedOrder(ctx, store.OwnedOrderParams{ID: id, OwnerID: owner})
	if err != nil {
		return o, err
	}
	if o.PaidAt.Valid {
		return o, nil
	}
	if OrderStatus(o, time.Now()) != "pending" {
		return o, ErrConflict
	}
	// The caller cannot set the price, transaction identity, or beneficiary.
	raw, err := json.Marshal(DemoReceipt{"subkite-demo", "demo-" + o.ID, o.ID, "paid", strconv.FormatInt(o.AmountMinor, 10), o.Currency})
	if err != nil {
		return o, err
	}
	return s.receive(ctx, raw, hex.EncodeToString(sign(s.key, raw)), true)
}

func (s *Service) Receive(ctx context.Context, raw []byte, signature string) (store.Order, error) {
	return s.receive(ctx, raw, signature, false)
}

func (s *Service) receive(ctx context.Context, raw []byte, signature string, interactive bool) (o store.Order, err error) {
	sig, e := hex.DecodeString(signature)
	if len(s.key) < 32 || e != nil || !hmac.Equal(sign(s.key, raw), sig) {
		return o, ErrSignature
	}
	var event DemoReceipt
	if json.Unmarshal(raw, &event) != nil || event.Merchant != "subkite-demo" || event.Status != "paid" || event.Order == "" || event.Transaction == "" || len(event.Transaction) > 160 {
		return o, ErrInvalid
	}
	amount, e := strconv.ParseInt(event.Amount, 10, 64)
	if e != nil || amount <= 0 || event.Currency == "" {
		return o, ErrInvalid
	}
	err = s.pool.InTx(ctx, func(tx *sql.Tx) error {
		q := s.locked(tx)
		var e error
		o, e = q.LockOrder(ctx, event.Order)
		if e != nil {
			return e
		}
		var original, ccy string
		var originalAmount int64
		e = tx.QueryRowContext(ctx, "SELECT order_id,amount_minor,currency FROM payment_events WHERE transaction_id=$1", event.Transaction).Scan(&original, &originalAmount, &ccy)
		if e == nil {
			if original != o.ID || originalAmount != amount || ccy != event.Currency {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		// In the local checkout cancellation may win the row lock. It must not
		// manufacture a paid event. A signed late channel receipt is kept for review.
		payable := OrderStatus(o, time.Now()) == "pending"
		if interactive && !payable {
			return ErrConflict
		}
		eligible := payable && amount == o.AmountMinor && event.Currency == o.Currency
		var newExpiry sql.NullTime
		if eligible && o.Kind != "purchase" {
			target, e := q.LockSubscription(ctx, o.TargetID)
			if e != nil {
				return e
			}
			eligible = target.OwnerID == o.OwnerID && canAdd(target, o.PlanID, time.Now())
			newExpiry = sql.NullTime{Time: target.ExpiresAt.Time.UTC().AddDate(0, 0, int(o.Days)), Valid: true}
		}
		result := "applied"
		if !eligible {
			result = "review"
		}
		tag, e := tx.ExecContext(ctx, `INSERT INTO payment_events(transaction_id,order_id,amount_minor,currency,result)
    VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, event.Transaction, o.ID, amount, event.Currency, result)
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
		if e = inbox.Add(ctx, tx, o.OwnerID, "payment."+result, o.ID, o.PlanName); e != nil {
			return e
		}
		if !eligible {
			if !o.PaidAt.Valid {
				if _, e = tx.ExecContext(ctx, "UPDATE orders SET status='review', paid_at=CURRENT_TIMESTAMP WHERE id=$1", o.ID); e != nil {
					return e
				}
				o.Status = "review"
			}
			return audit(ctx, tx, "", o.ID, "payment.review", "unmatched, late or extra receipt")
		}
		var sub store.Subscription
		if o.Kind == "purchase" {
			sub, e = q.CreateSubscription(ctx, store.CreateSubscriptionParams{
				ID: uuid.NewString(), OwnerID: o.OwnerID, PlanID: o.PlanID, PlanName: o.PlanName,
				QuotaBytes: o.QuotaBytes, LineSnapshot: o.LineSnapshot,
			})
		} else {
			sub, e = q.ApplyIncrease(ctx, store.ApplyIncreaseParams{
				ID: o.TargetID, IncrementBytes: o.QuotaBytes, NewExpiry: newExpiry, LineSnapshot: o.LineSnapshot,
			})
		}
		if e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, `INSERT INTO entitlements(order_id,subscription_id,version,quota_bytes,expires_at)
    VALUES ($1,$2,$3,$4,$5)`, o.ID, sub.ID, sub.Version, sub.QuotaBytes, sub.ExpiresAt); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO delivery_tasks(order_id) VALUES ($1)", o.ID); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, "UPDATE orders SET status='processing',subscription_id=$2,paid_at=CURRENT_TIMESTAMP WHERE id=$1", o.ID, sub.ID); e != nil {
			return e
		}
		if e = s.enqueue(ctx, tx, o.ID, sub.Version, 0, time.Time{}); e != nil {
			return e
		}
		if e = audit(ctx, tx, "", o.ID, "payment.applied", o.Kind); e != nil {
			return e
		}
		o, e = q.LockOrder(ctx, o.ID)
		return e
	})
	return
}
