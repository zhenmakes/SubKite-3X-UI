// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"errors"
	"strings"

	"github.com/zhenmakes/paykoi"
	"github.com/zhenmakes/paykoi/alipay"

	"subkite.local/subscriptions/internal/payments"
)

// Only a failed initial preflight proves that Refund has not been called.
// An error in a lookup-only retry says nothing about the original submission.
var errRefundNotSubmitted = errors.New("refund not submitted")

// The worker persists the request ID and approved amount before the first
// outbound call. An interrupted attempt can only look up that same refund.
type refundTrade struct {
	order, request string
	amount         int64
	live           bool
}

func (s *Service) refundAlipay(ctx context.Context, trade refundTrade, submit bool) (string, error) {
	preflightError := func(err error) (string, error) {
		if submit {
			err = errors.Join(errRefundNotSubmitted, err)
		}
		return "verifying", err
	}
	if trade.order == "" || trade.request == "" || trade.amount <= 0 {
		return preflightError(ErrInvalid)
	}
	// single_credit guarantees one applied event. Other receipts, including
	// overpayments under review, must never be used as the refund target.
	var revision int
	var number, transaction, app, seller string
	err := s.pool.QueryRowContext(ctx, `SELECT a.revision,a.out_trade_no,e.transaction_id,c.app_id,c.seller_id
		FROM orders o JOIN alipay_attempts a ON a.order_id=o.id
		JOIN alipay_settings c ON c.revision=a.revision
		JOIN payment_events e ON e.order_id=o.id AND e.result='applied'
		WHERE o.id=$1 AND o.kind='purchase' AND o.paid_at IS NOT NULL
		  AND o.granted_at IS NULL AND NOT o.legacy_payment
		  AND o.currency='CNY' AND o.amount_minor=$2 AND c.sandbox=$3
		  AND e.amount_minor=o.amount_minor AND e.currency=o.currency`,
		trade.order, trade.amount, !trade.live).Scan(&revision, &number, &transaction, &app, &seller)
	if err != nil {
		return preflightError(err)
	}
	prefix, env := "alipay-sandbox:", alipay.Sandbox
	if trade.live {
		prefix, env = "alipay-live:", alipay.Production
	}
	id, ok := strings.CutPrefix(transaction, prefix)
	if !ok || id == "" || number == "" {
		return preflightError(ErrConflict)
	}
	client, err := payments.ByRevision(ctx, s.pool, s.key, revision)
	if err != nil {
		return preflightError(err)
	}
	account := paykoi.AccountRef{Provider: "alipay", Environment: string(env), AppID: app, MerchantID: seller}
	amount := paykoi.Amount{Minor: trade.amount, Currency: paykoi.CNY}
	ref := paykoi.RefundRef{Payment: paykoi.PaymentRef{OrderID: number, TradeID: id}, RequestID: trade.request}
	if submit {
		// Verify both IDs and the paid total before the irreversible write.
		// Alipay prioritizes trade_no, so submit just that verified reference.
		p, err := client.Lookup(ctx, ref.Payment)
		if err != nil || p.Account != account || p.Ref != ref.Payment || p.State != paykoi.PaymentPaid || p.Amount != amount {
			return preflightError(errors.Join(ErrPaymentQuery, err))
		}
		// From here onward even a timeout may represent committed funds.
		writeRef := ref
		writeRef.Payment.OrderID = ""
		result, err := client.Refund(ctx, paykoi.RefundRequest{Ref: writeRef, Amount: amount, OriginalAmount: &amount})
		if err != nil || result.Account != account || result.Ref != ref {
			return "verifying", ErrPaymentQuery
		}
	}
	// refund_fee in the submission reply is cumulative. Only a signed
	// single-request lookup can confirm the approved amount and outcome.
	result, err := client.LookupRefund(ctx, ref)
	if err != nil || result.Account != account || result.Ref != ref {
		return "verifying", ErrPaymentQuery
	}
	if result.State != paykoi.OperationSucceeded {
		return "verifying", nil
	}
	if result.Amount == nil || *result.Amount != amount {
		return "verifying", ErrPaymentQuery
	}
	return "refunded", nil
}
