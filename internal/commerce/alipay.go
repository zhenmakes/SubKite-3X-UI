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
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zhenmakes/paykoi"
	"github.com/zhenmakes/paykoi/alipay"

	"subkite.local/subscriptions/internal/payments"
	"subkite.local/subscriptions/internal/store"
)

const AlipayNotifyPath = "/api/payments/alipay/notify"

var (
	ErrCheckoutExpired = errors.New("too little time to start checkout")
	ErrCheckLater      = errors.New("payment query throttled")
	ErrUnconfirmed     = errors.New("payment not confirmed")
	ErrPaymentQuery    = errors.New("payment query unavailable")
)

// SetPaymentOrigin runs at startup with the validated customer origin, never
// with a request host, forwarded header or user-supplied callback URL.
func (s *Service) SetPaymentOrigin(origin string) {
	s.paymentOrigin = strings.TrimSuffix(origin, "/")
}

func (s *Service) PaymentURLs() (notifyURL, returnURL string) {
	if s == nil || s.paymentOrigin == "" {
		return "", ""
	}
	return s.paymentOrigin + AlipayNotifyPath, s.paymentOrigin + "/orders?alipay=return"
}

type alipayAttempt struct {
	order, number string
	revision      int
}

// Locking the order serializes checkout, cancellation and grants. Repeated
// clicks reuse the merchant trade number. Signing is local; no network I/O
// takes place inside the transaction.
func (s *Service) Checkout(ctx context.Context, id, owner string) (string, error) {
	notify, back := s.PaymentURLs()
	if notify == "" {
		return "", ErrDisabled
	}
	var redirect string
	err := s.pool.InTx(ctx, func(tx *sql.Tx) error {
		o, err := s.locked(tx).LockOrder(ctx, id)
		if err != nil {
			return err
		}
		if o.OwnerID != owner {
			return sql.ErrNoRows
		}
		if o.LegacyPayment || o.XuiDelivery || o.Currency != paykoi.CNY || o.AmountMinor <= 0 {
			return ErrDisabled
		}
		if OrderStatus(o, time.Now()) != "pending" || o.PaidAt.Valid || o.GrantedAt.Valid || o.SubscriptionID.Valid || o.ReviewPending > 0 {
			return ErrConflict
		}
		if !o.PayBefore.Valid || time.Until(o.PayBefore.Time) < time.Minute {
			return ErrCheckoutExpired
		}
		rev, client, err := payments.Current(ctx, tx, s.key)
		if err != nil {
			return err
		}
		var number string
		var previous int
		err = tx.QueryRowContext(ctx, "SELECT out_trade_no,revision FROM alipay_attempts WHERE order_id=$1", id).Scan(&number, &previous)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			number = strings.ReplaceAll(uuid.NewString(), "-", "")
			if _, err = tx.ExecContext(ctx, "INSERT INTO alipay_attempts(order_id,out_trade_no,revision) VALUES ($1,$2,$3)", id, number, rev); err != nil {
				return err
			}
			if err = audit(ctx, tx, owner, id, "payment.alipay_checkout", "sandbox"); err != nil {
				return err
			}
		case err != nil:
			return err
		case previous != rev:
			// Never send a second merchant the same order or start a fresh
			// payment with credentials that the operator has superseded.
			return payments.ErrConflict
		}
		result, err := client.Create(ctx, paykoi.CreateRequest{
			OrderID: number, Subject: "SubKite 沙箱订单 " + number,
			Amount:    paykoi.Amount{Minor: o.AmountMinor, Currency: o.Currency},
			NotifyURL: notify, ReturnURL: back + "&order=" + url.QueryEscape(id), ExpiresAt: o.PayBefore.Time,
		})
		if err != nil {
			return err
		}
		redirect = result.RedirectURL
		return nil
	})
	if err != nil {
		return "", err
	}
	return redirect, nil
}

// ReceiveAlipay uses the untrusted reference only to look up the original
// verifier. Signed non-settlement events are acknowledged without delivery.
func (s *Service) ReceiveAlipay(ctx context.Context, form url.Values) error {
	var a alipayAttempt
	a.number = form.Get("out_trade_no")
	if len(form["out_trade_no"]) != 1 || len(a.number) != 32 || strings.ContainsRune(a.number, 0) {
		return ErrInvalid
	}
	err := s.pool.QueryRowContext(ctx, "SELECT order_id,revision FROM alipay_attempts WHERE out_trade_no=$1", a.number).Scan(&a.order, &a.revision)
	if err != nil {
		return err
	}
	client, err := payments.ByRevision(ctx, s.pool, s.key, a.revision)
	if err != nil {
		return err
	}
	p, err := client.VerifyNotify(form)
	if err != nil {
		return ErrSignature
	}
	if p.Status != paykoi.StatusPaid {
		return nil
	}
	_, err = s.settleAlipay(ctx, a, p)
	return err
}

// CheckAlipay can reconcile an in-flight payment after a switch-off, a late
// callback, or a lost browser session. Never trust a browser's return fields.
func (s *Service) CheckAlipay(ctx context.Context, id, owner string) (store.Order, error) {
	o, err := store.New(s.pool).OwnedOrder(ctx, store.OwnedOrderParams{ID: id, OwnerID: owner})
	if err != nil {
		return store.Order{}, err
	}
	a := alipayAttempt{order: id}
	if err = s.pool.QueryRowContext(ctx, "SELECT out_trade_no,revision FROM alipay_attempts WHERE order_id=$1", id).Scan(&a.number, &a.revision); err != nil {
		return store.Order{}, err
	}
	if o.PaidAt.Valid {
		return o, nil
	}
	now := time.Now().Unix()
	res, err := s.pool.ExecContext(ctx, "UPDATE alipay_attempts SET last_query_at=$1 WHERE order_id=$2 AND last_query_at<=$3", now, id, now-5)
	if err != nil {
		return store.Order{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return store.Order{}, err
	} else if n != 1 {
		return store.Order{}, ErrCheckLater
	}
	client, err := payments.ByRevision(ctx, s.pool, s.key, a.revision)
	if err != nil {
		return store.Order{}, err
	}
	return s.queryAlipay(ctx, a, client)
}

func (s *Service) queryAlipay(ctx context.Context, a alipayAttempt, client paykoi.Querier) (store.Order, error) {
	p, err := client.Query(ctx, a.number)
	if err != nil {
		var api *alipay.APIError
		if errors.As(err, &api) && api.SubCode == "ACQ.TRADE_NOT_EXIST" {
			return store.Order{}, ErrUnconfirmed
		}
		return store.Order{}, ErrPaymentQuery
	}
	return s.settleAlipay(ctx, a, p)
}

func (s *Service) settleAlipay(ctx context.Context, a alipayAttempt, p paykoi.Payment) (store.Order, error) {
	if p.OrderID != a.number || p.TradeID == "" {
		return store.Order{}, ErrInvalid
	}
	if p.Status != paykoi.StatusPaid {
		return store.Order{}, ErrUnconfirmed
	}
	return s.applyVerified(ctx, Receipt{
		Transaction: "alipay-sandbox:" + p.TradeID, Order: a.order,
		Amount: p.Amount.Minor, Currency: p.Amount.Currency,
	})
}
