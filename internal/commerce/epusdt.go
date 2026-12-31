// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/zhenmakes/paykoi"
	"github.com/zhenmakes/paykoi/epusdt"

	"subkite.local/subscriptions/internal/payments"
	"subkite.local/subscriptions/internal/store"
)

const EpusdtNotifyPath = "/api/payments/epusdt/notify"

func (s *Service) EpusdtURLs() (notify, back string) {
	if s == nil || s.paymentOrigin == "" {
		return "", ""
	}
	return s.paymentOrigin + EpusdtNotifyPath, s.paymentOrigin + "/orders?epusdt=return"
}

type epusdtAttempt struct {
	revision                       int
	number, trade, amount, address string
	expiry                         int64
}

func readEpusdtAttempt(ctx context.Context, db store.DBTX, id string) (epusdtAttempt, error) {
	var a epusdtAttempt
	err := db.QueryRowContext(ctx, `SELECT revision,merchant_no,COALESCE(trade_id,''),actual_amount,receive_address,expires_at
        FROM epusdt_attempts WHERE order_id=$1`, id).Scan(&a.revision, &a.number, &a.trade, &a.amount, &a.address, &a.expiry)
	return a, err
}

// The gateway fixes the quote lifetime. Never offer a link beyond either deadline.
func (a epusdtAttempt) checkout(origin string, payBefore time.Time) (CheckoutResult, error) {
	deadline := time.Unix(a.expiry, 0).UTC()
	if payBefore.Before(deadline) {
		deadline = payBefore
	}
	if !time.Now().Before(deadline) {
		return CheckoutResult{}, ErrEpusdtExpired
	}
	return CheckoutResult{Method: "epusdt", URL: origin + "/pay/checkout-counter/" + a.trade, ExpiresAt: &deadline}, nil
}

func (s *Service) checkoutEpusdt(ctx context.Context, id, owner string, live bool) (CheckoutResult, error) {
	notify, back := s.EpusdtURLs()
	var a epusdtAttempt
	var cfg payments.EpusdtSettings
	var order store.Order
	var client *epusdt.Client
	err := s.pool.InTx(ctx, func(tx *sql.Tx) error {
		var err error
		order, err = s.payableOrder(ctx, tx, id, owner, "epusdt")
		if err != nil {
			return err
		}
		if order.AmountMinor <= 1 {
			return ErrInvalid
		}
		cfg, err = payments.EpusdtLatest(ctx, tx)
		if err != nil {
			return err
		}
		if !cfg.Enabled {
			return payments.ErrDisabled
		}
		// GMPay does not expose a sandbox switch. Only explicitly confirmed live payments.
		if err = s.checkEnvironment(ctx, tx, order, false, live); err != nil {
			return err
		}
		client, err = cfg.ClientWithTransport(s.key, s.epusdtTransport)
		if err != nil {
			return err
		}
		a, err = readEpusdtAttempt(ctx, tx, id)
		if err == nil {
			if a.revision != cfg.Revision {
				return payments.ErrConflict
			}
			if a.trade != "" {
				return nil
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if time.Until(order.PayBefore.Time) < time.Minute {
			return ErrCheckoutExpired
		}
		if a.number != "" {
			return nil
		}
		// The compact order UUID stays searchable at the gateway even if the
		// create response is lost. Never issue a new number on retry.
		a.number = strings.ReplaceAll(order.ID, "-", "")
		if len(a.number) != 32 {
			return ErrInvalid
		}
		a.revision = cfg.Revision
		if _, err = tx.ExecContext(ctx, `INSERT INTO epusdt_attempts(order_id,revision,merchant_no) VALUES($1,$2,$3)`, id, a.revision, a.number); err != nil {
			return err
		}
		return audit(ctx, tx, owner, id, "payment.epusdt_checkout", "live")
	})
	if err != nil {
		return CheckoutResult{}, err
	}
	if a.trade != "" {
		return a.checkout(cfg.GatewayURL, order.PayBefore.Time)
	}

	req := paykoi.CreateRequest{
		OrderID: a.number, Subject: "SubKite " + a.number,
		Amount:    paykoi.Amount{Currency: order.Currency, Minor: order.AmountMinor},
		NotifyURL: notify, ReturnURL: back + "&order=" + url.QueryEscape(id),
	}
	ticket, err := client.CreateTransaction(ctx, req)
	if err != nil || ticket.OrderID != a.number || ticket.Amount != req.Amount {
		return CheckoutResult{}, ErrCheckoutUnavailable
	}
	// Keep the quote even if cancellation or a settings change raced the response.
	// No buyer receives a stale redirect. A late payment can still be reviewed.
	var stale error
	err = s.pool.InTx(ctx, func(tx *sql.Tx) error {
		o, err := s.locked(tx).LockOrder(ctx, id)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE epusdt_attempts SET trade_id=$1,actual_amount=$2,receive_address=$3,expires_at=$4
            WHERE order_id=$5 AND merchant_no=$6 AND revision=$7 AND trade_id IS NULL`,
			ticket.TradeID, ticket.ActualAmount, ticket.ReceiveAddress, ticket.ExpiresAt.Unix(), id, a.number, a.revision)
		if err != nil {
			return err
		}
		a, err = readEpusdtAttempt(ctx, tx, id)
		if err != nil {
			return err
		}
		if a.trade != ticket.TradeID || a.amount != ticket.ActualAmount || a.address != ticket.ReceiveAddress {
			return ErrConflict
		}
		current, err := payments.EpusdtLatest(ctx, tx)
		if err != nil {
			return err
		}
		switch {
		case o.OwnerID != owner || OrderStatus(o, time.Now()) != "pending" || o.PaidAt.Valid || o.GrantedAt.Valid || o.SubscriptionID.Valid || o.ReviewPending > 0 ||
			(o.XuiDelivery && !o.AutoDelivery) || o.LegacyPayment || o.AmountMinor != order.AmountMinor || o.Currency != order.Currency || !o.PayBefore.Time.Equal(order.PayBefore.Time):
			stale = ErrConflict
		case !current.Enabled:
			stale = payments.ErrDisabled
		case current.Revision != a.revision:
			stale = payments.ErrConflict
		case o.AutoDelivery:
			_, stale = s.autoTargets(ctx, tx, o)
		}
		return nil
	})
	if err != nil {
		return CheckoutResult{}, err
	}
	if stale != nil {
		return CheckoutResult{}, stale
	}
	return a.checkout(cfg.GatewayURL, order.PayBefore.Time)
}

var (
	ErrEpusdtExpired    = errors.New("epusdt payment expired")
	ErrEpusdtReview     = errors.New("epusdt gateway requires review")
	ErrEpusdtConfirming = errors.New("epusdt payment awaiting confirmation")
)

// The public status endpoint does not authenticate the amount, merchant or
// transaction hash. Even status 2 must wait for the signed callback.
func (s *Service) checkEpusdt(ctx context.Context, o store.Order) (store.Order, error) {
	if o.PaidAt.Valid {
		return o, nil
	}
	a, err := readEpusdtAttempt(ctx, s.pool, o.ID)
	if err != nil {
		return store.Order{}, err
	}
	if a.trade == "" {
		return store.Order{}, ErrEpusdtReview
	}
	now := time.Now().Unix()
	res, err := s.pool.ExecContext(ctx, "UPDATE epusdt_attempts SET last_query_at=$1 WHERE order_id=$2 AND last_query_at<=$3", now, o.ID, now-5)
	if err != nil {
		return store.Order{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return store.Order{}, err
	} else if n != 1 {
		return store.Order{}, ErrCheckLater
	}
	cfg, err := payments.EpusdtByRevision(ctx, s.pool, a.revision)
	if err != nil {
		return store.Order{}, err
	}
	client, err := cfg.ClientWithTransport(s.key, s.epusdtTransport)
	if err != nil {
		return store.Order{}, err
	}
	status, err := client.CheckStatus(ctx, a.trade)
	if err != nil {
		return store.Order{}, ErrPaymentQuery
	}
	switch status {
	case 2:
		// The signed callback may have committed while we were polling.
		latest, err := store.New(s.pool).OwnedOrder(ctx, store.OwnedOrderParams{ID: o.ID, OwnerID: o.OwnerID})
		if err != nil || latest.PaidAt.Valid {
			return latest, err
		}
		return store.Order{}, ErrEpusdtConfirming
	case 3:
		return store.Order{}, ErrEpusdtExpired
	case 5:
		return store.Order{}, ErrEpusdtConfirming
	case 6:
		return store.Order{}, ErrEpusdtReview
	}
	return store.Order{}, ErrUnconfirmed
}

// The untrusted order number only selects a stored key. The original quote,
// verified callback and merchant order must agree before crediting CNY.
func (s *Service) ReceiveEpusdt(ctx context.Context, in paykoi.WebhookInput) (paykoi.Acknowledgement, error) {
	var hint struct {
		Number string `json:"order_id"`
	}
	var ack paykoi.Acknowledgement
	if json.Unmarshal(in.Body, &hint) != nil || len(hint.Number) != 32 {
		return ack, ErrInvalid
	}
	var a epusdtAttempt
	var id string
	var price paykoi.Amount
	err := s.pool.QueryRowContext(ctx, `SELECT a.order_id,a.revision,COALESCE(a.trade_id,''),a.actual_amount,a.receive_address,o.amount_minor,o.currency
        FROM epusdt_attempts a JOIN orders o ON o.id=a.order_id WHERE a.merchant_no=$1`, hint.Number).
		Scan(&id, &a.revision, &a.trade, &a.amount, &a.address, &price.Minor, &price.Currency)
	if err != nil {
		return ack, err
	}
	cfg, err := payments.EpusdtByRevision(ctx, s.pool, a.revision)
	if err != nil {
		return ack, err
	}
	client, err := cfg.Client(s.key)
	if err != nil {
		return ack, err
	}
	event, err := client.VerifyCallback(ctx, in)
	if err != nil {
		return ack, ErrSignature
	}
	if a.trade == "" {
		return ack, ErrPaymentQuery
	}
	if event.PID != cfg.PID || event.OrderID != hint.Number || event.TradeID != a.trade || event.Amount != price ||
		event.ActualAmount != a.amount || event.ReceiveAddress != a.address || event.BlockTransactionID == "" {
		return ack, ErrInvalid
	}
	_, err = s.applyVerified(ctx, Receipt{provider: "epusdt", live: true, Transaction: "epusdt-tron:" + event.BlockTransactionID,
		Order: id, Amount: price.Minor, Currency: price.Currency})
	if err != nil {
		return ack, err
	}
	return event.Ack, nil
}
