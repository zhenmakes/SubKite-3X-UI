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
	ErrCheckoutExpired     = errors.New("too little time to start checkout")
	ErrCheckoutUnavailable = errors.New("checkout unavailable")
	ErrCheckoutPermission  = errors.New("alipay QR checkout permission denied")
	ErrCheckLater          = errors.New("payment query throttled")
	ErrUnconfirmed         = errors.New("payment not confirmed")
	ErrPaymentQuery        = errors.New("payment query unavailable")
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
	live          bool
}

func findAttempt(ctx context.Context, db store.DBTX, id string) (alipayAttempt, error) {
	a := alipayAttempt{order: id}
	err := db.QueryRowContext(ctx, "SELECT a.out_trade_no,a.revision,NOT c.sandbox FROM alipay_attempts a JOIN alipay_settings c ON c.revision=a.revision WHERE a.order_id=$1", id).Scan(&a.number, &a.revision, &a.live)
	return a, err
}

type CheckoutResult struct {
	Method, URL, QRCode string
	ExpiresAt           *time.Time
}

// Checkout keeps the desktop redirect for existing clients.
func (s *Service) Checkout(ctx context.Context, id, owner string) (string, error) {
	result, err := s.CheckoutWithMethod(ctx, id, owner, "desktop")
	return result.URL, err
}

func (s *Service) payableOrder(ctx context.Context, tx *sql.Tx, id, owner, provider string) (store.Order, error) {
	o, err := s.locked(tx).LockOrder(ctx, id)
	if err != nil {
		return store.Order{}, err
	}
	if o.OwnerID != owner {
		return store.Order{}, sql.ErrNoRows
	}
	if o.LegacyPayment || (o.XuiDelivery && !o.AutoDelivery) || o.Currency != paykoi.CNY || o.AmountMinor <= 0 {
		return store.Order{}, ErrDisabled
	}
	if OrderStatus(o, time.Now()) != "pending" || o.PaidAt.Valid || o.GrantedAt.Valid || o.SubscriptionID.Valid || o.ReviewPending > 0 {
		return store.Order{}, ErrConflict
	}
	if !o.PayBefore.Valid {
		return store.Order{}, ErrCheckoutExpired
	}
	p, err := s.locked(tx).OrderPayment(ctx, id)
	if err != nil {
		return store.Order{}, err
	}
	if p.Provider != "" && p.Provider != provider {
		return store.Order{}, ErrChannelBound
	}
	if o.AutoDelivery {
		if _, err := s.autoTargets(ctx, tx, o); err != nil {
			return store.Order{}, err
		}
	}
	return o, nil
}

func (s *Service) checkoutOrder(ctx context.Context, tx *sql.Tx, id, owner string) (store.Order, error) {
	o, err := s.payableOrder(ctx, tx, id, owner, "alipay")
	if err != nil {
		return store.Order{}, err
	}
	if time.Until(o.PayBefore.Time) < time.Minute {
		return store.Order{}, ErrCheckoutExpired
	}
	return o, nil
}

// CheckoutWithMethod is the sandbox-only entry point for older clients.
func (s *Service) CheckoutWithMethod(ctx context.Context, id, owner, method string) (CheckoutResult, error) {
	return s.CheckoutInEnvironment(ctx, id, owner, method, false)
}

// A live request is a confirmation, never a way for the buyer to choose
// merchant credentials. Fail closed when a cached checkout page is stale.
func (s *Service) checkEnvironment(ctx context.Context, tx *sql.Tx, o store.Order, sandbox, live bool) error {
	if sandbox == live || live && !payments.ValidLiveURL(s.paymentOrigin) || o.AutoDelivery && !live {
		return payments.ErrConflict
	}
	// Renewals and top-ups cannot turn a sandbox receipt into paid quota.
	if o.TargetID != "" {
		p, err := s.locked(tx).OrderPayment(ctx, o.ID)
		if err != nil {
			return err
		}
		if p.TargetEnvironment != "" && (p.TargetEnvironment == "live") != live {
			return ErrChannelBound
		}
	}
	return nil
}

// CheckoutInEnvironment binds each payment to the active merchant revision.
// The order lock serializes this binding with cancellation and grants.
func (s *Service) CheckoutInEnvironment(ctx context.Context, id, owner, method string, live bool) (CheckoutResult, error) {
	if method == "epusdt" {
		return s.checkoutEpusdt(ctx, id, owner, live)
	}
	if method == "stripe" {
		return s.checkoutStripe(ctx, id, owner, live)
	}
	if method != "desktop" && method != "wap" && method != "qr" {
		return CheckoutResult{}, ErrInvalid
	}
	notify, back := s.PaymentURLs()
	if notify == "" {
		return CheckoutResult{}, ErrDisabled
	}
	var client *alipay.Client
	var attempt alipayAttempt
	var req paykoi.StartRequest
	var session paykoi.CheckoutSession
	err := s.pool.InTx(ctx, func(tx *sql.Tx) error {
		o, err := s.checkoutOrder(ctx, tx, id, owner)
		if err != nil {
			return err
		}
		cfg, err := payments.Latest(ctx, tx)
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
		attempt, err = findAttempt(ctx, tx, id)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			attempt.number = strings.ReplaceAll(uuid.NewString(), "-", "")
			attempt.revision = rev
			attempt.live = live
			if _, err = tx.ExecContext(ctx, "INSERT INTO alipay_attempts(order_id,out_trade_no,revision) VALUES ($1,$2,$3)", id, attempt.number, rev); err != nil {
				return err
			}
			if err = schedulePaymentCheck(ctx, tx, o); err != nil {
				return err
			}
			mode := "sandbox"
			if live {
				mode = "live"
			}
			if err = audit(ctx, tx, owner, id, "payment.alipay_checkout", mode); err != nil {
				return err
			}
		case err != nil:
			return err
		case attempt.revision != rev:
			// Never send a second merchant the same order or start a fresh
			// payment with credentials that the operator has superseded.
			return payments.ErrConflict
		}
		subject := "SubKite 沙箱订单 "
		if live {
			subject = "SubKite 订单 "
		}
		req.Order = paykoi.CreateRequest{
			OrderID: attempt.number, Subject: subject + attempt.number,
			Amount:    paykoi.Amount{Minor: o.AmountMinor, Currency: o.Currency},
			NotifyURL: notify, ExpiresAt: o.PayBefore.Time,
		}
		if method == "qr" {
			// Commit before any network I/O. A notification may arrive before
			// the QR response, or the request may time out after submission.
			return nil
		}
		req.Order.ReturnURL = back + "&order=" + url.QueryEscape(id)
		if method == "wap" {
			session, err = client.StartWAP(ctx, req)
		} else {
			session, err = client.Start(ctx, req)
		}
		return err
	})
	if err != nil {
		return CheckoutResult{}, err
	}
	if method == "qr" {
		return s.checkoutQR(ctx, owner, attempt, client, req)
	}
	redirect, ok := session.Next.(paykoi.Redirect)
	if !ok || redirect.URL == "" {
		return CheckoutResult{}, ErrCheckoutUnavailable
	}
	return CheckoutResult{Method: method, URL: redirect.URL, ExpiresAt: session.ExpiresAt}, nil
}

func (s *Service) checkoutQR(ctx context.Context, owner string, a alipayAttempt, client *alipay.Client, req paykoi.StartRequest) (CheckoutResult, error) {
	session, err := client.StartQR(ctx, req)
	if err != nil {
		var api *alipay.APIError
		if errors.As(err, &api) && (api.SubCode == "ACQ.ACCESS_FORBIDDEN" || api.SubCode == "isv.insufficient-isv-permissions") {
			return CheckoutResult{}, ErrCheckoutPermission
		}
		if errors.Is(err, paykoi.ErrInvalidRequest) {
			return CheckoutResult{}, paykoi.ErrInvalidRequest
		}
		return CheckoutResult{}, ErrCheckoutUnavailable
	}
	qr, ok := session.Next.(paykoi.QRCode)
	if !ok || qr.Content == "" || session.ExpiresAt == nil || session.Ref.OrderID != req.Order.OrderID {
		return CheckoutResult{}, ErrCheckoutUnavailable
	}
	// A delayed precreate response is never proof that this order can still
	// be paid. Recheck both the order and the active merchant before display.
	err = s.pool.InTx(ctx, func(tx *sql.Tx) error {
		o, err := s.checkoutOrder(ctx, tx, a.order, owner)
		if err != nil {
			return err
		}
		if o.AmountMinor != req.Order.Amount.Minor || !o.PayBefore.Time.Equal(req.Order.ExpiresAt) {
			return ErrConflict
		}
		bound, err := findAttempt(ctx, tx, a.order)
		if err != nil {
			return err
		}
		if bound != a {
			return ErrConflict
		}
		settings, err := payments.Latest(ctx, tx)
		if err != nil {
			return err
		}
		if !settings.Enabled {
			return payments.ErrDisabled
		}
		if settings.Revision != a.revision {
			return payments.ErrConflict
		}
		return nil
	})
	if err != nil {
		return CheckoutResult{}, err
	}
	if !time.Now().Before(*session.ExpiresAt) {
		return CheckoutResult{}, ErrCheckoutExpired
	}
	return CheckoutResult{Method: "qr", QRCode: qr.Content, ExpiresAt: session.ExpiresAt}, nil
}

// ReceiveAlipay uses the untrusted reference only to look up the original
// verifier. Signed non-settlement events are acknowledged without delivery.
func (s *Service) ReceiveAlipay(ctx context.Context, form url.Values) error {
	var a alipayAttempt
	a.number = form.Get("out_trade_no")
	if len(form["out_trade_no"]) != 1 || len(a.number) != 32 || strings.ContainsRune(a.number, 0) {
		return ErrInvalid
	}
	err := s.pool.QueryRowContext(ctx, "SELECT a.order_id,a.revision,NOT c.sandbox FROM alipay_attempts a JOIN alipay_settings c ON c.revision=a.revision WHERE a.out_trade_no=$1", a.number).Scan(&a.order, &a.revision, &a.live)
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
	a, err := findAttempt(ctx, s.pool, id)
	if err != nil {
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
	prefix := "alipay-sandbox:"
	if a.live {
		prefix = "alipay-live:"
	}
	return s.applyVerified(ctx, Receipt{
		provider: "alipay", live: a.live,
		Transaction: prefix + p.TradeID, Order: a.order,
		Amount: p.Amount.Minor, Currency: p.Amount.Currency,
	})
}
