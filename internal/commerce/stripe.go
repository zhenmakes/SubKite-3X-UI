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
	"time"

	"github.com/google/uuid"
	"github.com/zhenmakes/paykoi"
	"github.com/zhenmakes/paykoi/stripe"

	"subkite.local/subscriptions/internal/payments"
	"subkite.local/subscriptions/internal/store"
)

const StripeWebhookPath = "/api/payments/stripe/webhook"

var (
	ErrChannelBound = errors.New("order already bound to another payment channel")
	ErrStripeWindow = errors.New("insufficient time for Stripe checkout")
)

func (s *Service) StripeURLs() (webhook, back string) {
	if s == nil || s.paymentOrigin == "" {
		return "", ""
	}
	return s.paymentOrigin + StripeWebhookPath, s.paymentOrigin + "/orders?stripe=return"
}

// SubKite's catalog and ledger currently price plans in CNY. The SDK
// supports other currencies without converting this merchant's prices.
func stripeAmount(o store.Order) bool {
	return o.Currency == paykoi.CNY && o.AmountMinor > 0 && o.AmountMinor <= 99_999_999
}

type stripeAttempt struct {
	order, request, session string
	revision                int
	live                    bool
}

func readStripeAttempt(ctx context.Context, db store.DBTX, id string) (stripeAttempt, error) {
	a := stripeAttempt{order: id}
	err := db.QueryRowContext(ctx, `SELECT a.revision,a.request_id,COALESCE(a.session_id,''),NOT c.sandbox FROM stripe_attempts a JOIN stripe_settings c ON c.revision=a.revision WHERE a.order_id=$1`, id).Scan(&a.revision, &a.request, &a.session, &a.live)
	return a, err
}

func (s *Service) checkoutStripe(ctx context.Context, id, owner string, live bool) (CheckoutResult, error) {
	_, back := s.StripeURLs()
	if back == "" {
		return CheckoutResult{}, ErrDisabled
	}
	var a stripeAttempt
	var client *stripe.Client
	var order paykoi.CreateRequest
	// The same order lock protects all channels and grants. Commit the
	// original account revision and idempotency key before contacting Stripe.
	err := s.pool.InTx(ctx, func(tx *sql.Tx) error {
		o, err := s.payableOrder(ctx, tx, id, owner, "stripe")
		if err != nil {
			return err
		}
		if !stripeAmount(o) {
			return ErrInvalid
		}
		cfg, err := payments.StripeLatest(ctx, tx)
		if err != nil {
			return err
		}
		if !cfg.Enabled {
			return payments.ErrDisabled
		}
		if err = s.checkEnvironment(ctx, tx, o, cfg.Sandbox, live); err != nil {
			return err
		}
		rev := cfg.Revision
		client, err = cfg.Client(s.key)
		if err != nil {
			return err
		}
		a, err = readStripeAttempt(ctx, tx, id)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if a.session == "" && time.Until(o.PayBefore.Time) < 31*time.Minute {
			return ErrStripeWindow
		}
		if errors.Is(err, sql.ErrNoRows) {
			a.request = uuid.NewString()
			a.revision = rev
			a.live = live
			if _, err = tx.ExecContext(ctx, `INSERT INTO stripe_attempts(order_id,revision,request_id) VALUES($1,$2,$3)`, id, rev, a.request); err != nil {
				return err
			}
			mode := "test"
			if live {
				mode = "live"
			}
			if err = audit(ctx, tx, owner, id, "payment.stripe_checkout", mode); err != nil {
				return err
			}
		} else if a.revision != rev {
			return payments.ErrConflict
		}
		order = paykoi.CreateRequest{
			OrderID: id, Subject: "SubKite " + id,
			Amount:    paykoi.Amount{Minor: o.AmountMinor, Currency: o.Currency},
			ReturnURL: back + "&order=" + url.QueryEscape(id), ExpiresAt: o.PayBefore.Time,
		}
		return nil
	})
	if err != nil {
		return CheckoutResult{}, err
	}
	var session paykoi.CheckoutSession
	if a.session == "" {
		session, err = client.Start(ctx, paykoi.StartRequest{Order: order, IdempotencyKey: a.request})
	} else {
		session, err = client.Resume(ctx, a.session, order)
	}
	if err != nil {
		return CheckoutResult{}, ErrCheckoutUnavailable
	}
	target, ok := session.Next.(paykoi.Redirect)
	if !ok || target.URL == "" || session.ExpiresAt == nil || session.SessionID == "" || session.Ref.OrderID != id {
		return CheckoutResult{}, ErrCheckoutUnavailable
	}
	// Persist the session even if the buyer cancels while Stripe is responding.
	// The redirect must not be returned for a stale order or merchant.
	var stale error
	err = s.pool.InTx(ctx, func(tx *sql.Tx) error {
		o, err := s.locked(tx).LockOrder(ctx, id)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE stripe_attempts SET session_id=$1
     WHERE order_id=$2 AND request_id=$3 AND revision=$4 AND (session_id IS NULL OR session_id=$1)`, session.SessionID, id, a.request, a.revision)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n != 1 {
			return ErrConflict
		}
		// The redirect can go stale while the session is being created. A
		// known session still needs reconciliation even after cancellation.
		if !o.PaidAt.Valid && !o.GrantedAt.Valid {
			if err = schedulePaymentCheck(ctx, tx, o); err != nil {
				return err
			}
		}
		cfg, err := payments.StripeLatest(ctx, tx)
		if err != nil {
			return err
		}
		switch {
		case o.OwnerID != owner || OrderStatus(o, time.Now()) != "pending" || o.ReviewPending != 0 || o.GrantedAt.Valid || o.PaidAt.Valid ||
			(o.XuiDelivery && !o.AutoDelivery) || o.LegacyPayment || o.SubscriptionID.Valid || o.AmountMinor != order.Amount.Minor || o.Currency != order.Amount.Currency ||
			!o.PayBefore.Time.Equal(order.ExpiresAt) || !time.Now().Before(*session.ExpiresAt):
			stale = ErrConflict
		case !cfg.Enabled:
			stale = payments.ErrDisabled
		case cfg.Revision != a.revision:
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
	return CheckoutResult{Method: "stripe", URL: target.URL, ExpiresAt: session.ExpiresAt}, nil
}

// CheckPayment selects the stored channel, never one named in a return URL.
func (s *Service) CheckPayment(ctx context.Context, id, owner string) (store.Order, error) {
	o, err := store.New(s.pool).OwnedOrder(ctx, store.OwnedOrderParams{ID: id, OwnerID: owner})
	if err != nil {
		return store.Order{}, err
	}
	p, err := store.New(s.pool).OrderPayment(ctx, id)
	if err != nil {
		return store.Order{}, err
	}
	switch p.Provider {
	case "epusdt":
		return s.checkEpusdt(ctx, o)
	case "alipay":
		return s.CheckAlipay(ctx, id, owner)
	case "stripe":
	default:
		return store.Order{}, sql.ErrNoRows
	}
	a, err := readStripeAttempt(ctx, s.pool, id)
	if err != nil {
		return store.Order{}, err
	}
	if o.PaidAt.Valid {
		return o, nil
	}
	if a.session == "" {
		return store.Order{}, ErrUnconfirmed
	}
	now := time.Now().Unix()
	res, err := s.pool.ExecContext(ctx, "UPDATE stripe_attempts SET last_query_at=$1 WHERE order_id=$2 AND last_query_at<=$3", now, id, now-5)
	if err != nil {
		return store.Order{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return store.Order{}, err
	} else if n != 1 {
		return store.Order{}, ErrCheckLater
	}
	client, err := payments.StripeByRevision(ctx, s.pool, s.key, a.revision)
	if err != nil {
		return store.Order{}, err
	}
	return s.lookupStripe(ctx, client, a, "")
}

// Re-read the exact saved Checkout Session even for signed webhooks. A
// Checkout completion may precede payment for delayed payment methods.
func (s *Service) lookupStripe(ctx context.Context, client *stripe.Client, a stripeAttempt, expectedPI string) (store.Order, error) {
	mode := "test"
	if a.live {
		mode = "live"
	}
	p, err := client.LookupSession(ctx, a.session)
	if err != nil || p.Ref.OrderID != a.order || p.Account.Provider != "stripe" || p.Account.Environment != mode {
		return store.Order{}, ErrPaymentQuery
	}
	if p.State != paykoi.PaymentPaid {
		return store.Order{}, ErrUnconfirmed
	}
	if p.Ref.PaymentID == "" || (expectedPI != "" && p.Ref.PaymentID != expectedPI) {
		return store.Order{}, ErrPaymentQuery
	}
	return s.applyVerified(ctx, Receipt{
		provider: "stripe", live: a.live,
		Transaction: "stripe-" + mode + ":" + p.Ref.PaymentID, Order: a.order, Amount: p.Amount.Minor, Currency: p.Amount.Currency,
	})
}

// ReceiveStripe uses the unsigned ID only to select a previously bound
// verifier. Authentication always covers the exact bytes received.
func (s *Service) ReceiveStripe(ctx context.Context, in paykoi.WebhookInput) error {
	var hint struct {
		Data struct {
			Object struct {
				ID string `json:"id"`
			} `json:"object"`
		} `json:"data"`
	}
	if json.Unmarshal(in.Body, &hint) != nil || len(hint.Data.Object.ID) > 255 || hint.Data.Object.ID == "" {
		return ErrInvalid
	}
	var a stripeAttempt
	err := s.pool.QueryRowContext(ctx, `SELECT a.order_id,a.revision,a.session_id,NOT c.sandbox FROM stripe_attempts a JOIN stripe_settings c ON c.revision=a.revision WHERE a.session_id=$1`, hint.Data.Object.ID).Scan(&a.order, &a.revision, &a.session, &a.live)
	var client *stripe.Client
	if errors.Is(err, sql.ErrNoRows) {
		// Shared endpoints can receive unrelated events. Only acknowledge these
		// after authenticating under the active account.
		_, client, err = payments.StripeCurrent(ctx, s.pool, s.key)
	} else if err == nil {
		client, err = payments.StripeByRevision(ctx, s.pool, s.key, a.revision)
	}
	if err != nil {
		return err
	}
	event, err := client.VerifyCheckoutEvent(ctx, in)
	if err != nil {
		return ErrSignature
	}
	if event.SessionID == "" {
		return nil
	}
	if a.session == "" {
		// Delay acknowledgement when a creation response has not yet committed.
		pending, err := readStripeAttempt(ctx, s.pool, event.Payment.Ref.OrderID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if pending.session == "" || pending.session == event.SessionID {
			return ErrPaymentQuery
		}
		return ErrInvalid
	}
	if event.SessionID != a.session || event.Payment.Ref.OrderID != a.order {
		return ErrInvalid
	}
	if event.Payment.State != paykoi.PaymentPaid {
		return nil
	}
	_, err = s.lookupStripe(ctx, client, a, event.Payment.Ref.PaymentID)
	return err
}
