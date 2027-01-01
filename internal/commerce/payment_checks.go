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
	"log/slog"
	"time"

	"subkite.local/subscriptions/internal/store"
)

const (
	paymentCheckWindow  = 24 * time.Hour
	paymentCheckLease   = time.Minute
	paymentCheckTimeout = 20 * time.Second
)

// Schedule inside the transaction that first makes the provider binding
// queryable. Reopening a checkout cannot postpone, reset or revive a job.
func schedulePaymentCheck(ctx context.Context, tx *sql.Tx, o store.Order) error {
	now := time.Now()
	next := now.Add(time.Minute)
	if near := o.PayBefore.Time.Add(-30 * time.Second); near.Before(next) {
		next = near
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO payment_checks(order_id,next_at)
        VALUES ($1,$2) ON CONFLICT(order_id) DO NOTHING`, o.ID, max(next.Unix(), now.Unix()))
	return err
}

// Schedule relative to the immutable cutoff, never to the number of times a
// worker has restarted. Skip missed slots rather than replaying the backlog.
func nextPaymentCheck(now, deadline time.Time, retry bool) int64 {
	if near := deadline.Add(-30 * time.Second); now.Add(5 * time.Second).Before(near) {
		interval := 5 * time.Minute
		if retry {
			interval = time.Minute
		}
		return min(now.Add(interval).Unix(), near.Unix())
	}
	for _, delay := range [...]time.Duration{
		time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour, 12 * time.Hour, paymentCheckWindow - 5*time.Minute,
	} {
		if slot := deadline.Add(delay); slot.After(now.Add(5 * time.Second)) {
			return slot.Unix()
		}
	}
	return 0
}

type paymentCheck struct {
	order, owner, state string
	attempts            int
	last, next          int64
	deadline            time.Time
}

// Reading candidates does not take the SQLite writer lock on an idle site.
func (s *Service) duePaymentCheck(ctx context.Context, now time.Time) (paymentCheck, error) {
	var c paymentCheck
	err := s.pool.QueryRowContext(ctx, `SELECT c.order_id,o.owner_id,c.state,c.attempts,c.last_at,c.next_at,o.pay_before
        FROM payment_checks c JOIN orders o ON o.id=c.order_id
        WHERE c.next_at>0 AND c.next_at<=$1 AND o.paid_at IS NULL AND o.granted_at IS NULL
        AND NOT o.legacy_payment AND o.subscription_id IS NULL AND o.review_pending=0 AND o.review_returned=0
        AND o.status IN ('pending','expired','cancelled')
        AND (EXISTS (SELECT 1 FROM alipay_attempts a WHERE a.order_id=o.id)
            OR EXISTS (SELECT 1 FROM stripe_attempts s WHERE s.order_id=o.id AND s.session_id<>''))
        ORDER BY c.next_at,c.order_id LIMIT 1`, now.Unix()).Scan(&c.order, &c.owner, &c.state, &c.attempts, &c.last, &c.next, &c.deadline)
	return c, err
}

// A restart after the observation window cannot tell us whether money moved.
// Preserve the last real check; clear a batch without delaying current trades.
func (s *Service) expirePaymentChecks(ctx context.Context, now time.Time) error {
	_, err := s.pool.ExecContext(ctx, `UPDATE payment_checks SET state='attention',next_at=0
        WHERE next_at>0 AND next_at<=$1 AND order_id IN (
            SELECT c.order_id FROM payment_checks c JOIN orders o ON o.id=c.order_id
            WHERE c.next_at>0 AND c.next_at<=$1 AND o.pay_before<=$2
            ORDER BY c.next_at,c.order_id LIMIT 128)`, now.Unix(), now.UTC().Add(-paymentCheckWindow))
	return err
}

// Only one worker can advance the exact generation it read. While checking,
// next_at doubles as a lease; a lost process therefore needs no cleanup job.
func (s *Service) claimPaymentCheck(ctx context.Context, c paymentCheck, now time.Time) (bool, error) {
	res, err := s.pool.ExecContext(ctx, `UPDATE payment_checks
        SET state='checking',last_at=$1,next_at=$2,attempts=attempts+1
        WHERE order_id=$3 AND next_at=$4 AND attempts=$5`,
		now.Unix(), now.Add(paymentCheckLease).Unix(), c.order, c.next, c.attempts)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (s *Service) finishPaymentCheck(ctx context.Context, c paymentCheck, now time.Time, queryErr error) error {
	state := "unconfirmed"
	retry := !errors.Is(queryErr, ErrUnconfirmed)
	next := nextPaymentCheck(now, c.deadline, retry)
	switch {
	case queryErr == nil:
		// applyVerified normally already retired the row, including when a
		// callback was received between the claim and the provider response.
		state, next = "settled", 0
	case errors.Is(queryErr, ErrCheckLater):
		// A buyer just checked manually. Keep the shared five-second limit
		// and don't count a local throttle as a provider request.
		if c.state == "checking" {
			c.state = "retrying"
		}
		_, err := s.pool.ExecContext(ctx, `UPDATE payment_checks SET state=$1,attempts=$2,last_at=$3,next_at=$4
            WHERE order_id=$5 AND state='checking' AND attempts=$6`,
			c.state, c.attempts, c.last, now.Unix()+5, c.order, c.attempts+1)
		return err
	case next == 0 && retry:
		state = "attention"
	case next == 0:
		state = "finished"
	case retry:
		state = "retrying"
	}
	// A signed callback, another worker or a manual lookup may already have
	// settled this order. A late response must not re-open its schedule.
	_, err := s.pool.ExecContext(ctx, `UPDATE payment_checks SET state=$1,next_at=$2
        WHERE order_id=$3 AND state='checking' AND attempts=$4`, state, next, c.order, c.attempts+1)
	return err
}

func (s *Service) checkOnePayment(ctx context.Context) (bool, error) {
	now := time.Now()
	c, err := s.duePaymentCheck(ctx, now)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !now.Before(c.deadline.Add(paymentCheckWindow)) {
		return true, s.expirePaymentChecks(ctx, now)
	}
	ok, err := s.claimPaymentCheck(ctx, c, now)
	if err != nil || !ok {
		return false, err
	}
	// Query the original merchant and trade, outside any transaction. The
	// existing verifier alone decides whether to credit or open a review.
	queryCtx, cancel := context.WithTimeout(ctx, paymentCheckTimeout)
	_, queryErr := s.CheckPayment(queryCtx, c.order, c.owner)
	cancel()
	if err = ctx.Err(); err != nil {
		return true, err
	}
	return true, s.finishPaymentCheck(ctx, c, time.Now(), queryErr)
}

// RunPaymentChecks is independent of panel maintenance and SMTP. Bound
// outbound traffic even after downtime. Each worker uses one request at a time.
func (s *Service) RunPaymentChecks(ctx context.Context) {
	for ctx.Err() == nil {
		more, err := s.checkOnePayment(ctx)
		delay := 5 * time.Second
		if err != nil && ctx.Err() == nil {
			slog.Warn("payment checks deferred")
		} else if more {
			delay = 250 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}
