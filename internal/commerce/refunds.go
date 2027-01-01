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
	"strings"
	"time"

	"github.com/google/uuid"
	"subkite.local/subscriptions/internal/inbox"
	"subkite.local/subscriptions/internal/store"
)

func (s *Service) ChangeRefund(ctx context.Context, actor, order string, admin bool, in RefundInput) error {
	in.Reason = strings.TrimSpace(in.Reason)
	if !validSalesReason(in.Reason) || in.Revision < 0 || (in.Action != "approve" && in.ConfirmLive) {
		return ErrInvalid
	}
	if !admin && in.Action != "request" {
		return ErrDisabled
	}
	return s.pool.InTx(ctx, func(tx *sql.Tx) error {
		q := s.locked(tx)
		o, err := q.LockOrder(ctx, order)
		if err != nil {
			return err
		}
		if !admin && actor != o.OwnerID {
			return sql.ErrNoRows
		}
		if !o.SubscriptionID.Valid {
			return ErrConflict
		}
		sub, err := q.LockSubscription(ctx, o.SubscriptionID.String)
		if err != nil {
			return err
		}
		if err = s.afterScope(ctx, tx, actor, o, admin); err != nil {
			return err
		}
		now := time.Now().UTC()
		var state string
		var revision int
		var wasPaused, live bool
		var created int64
		err = tx.QueryRowContext(ctx, s.pool.ForUpdate(`SELECT state,revision,was_paused,live,created_at FROM order_refunds WHERE order_id=$1`), order).
			Scan(&state, &revision, &wasPaused, &live, &created)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if in.Revision != revision {
			return ErrConflict
		}
		action := "refund." + in.Action
		switch in.Action {
		case "request":
			if state != "" {
				return ErrConflict
			}
			ok, e := refundEligible(ctx, tx, o, sub, now)
			if e != nil {
				return e
			}
			if !ok {
				return ErrDisabled
			}
			source, e := q.OrderPayment(ctx, o.ID)
			if e != nil {
				return e
			}
			if source.Provider != "alipay" {
				return ErrDisabled
			}
			request := strings.ReplaceAll(uuid.NewString(), "-", "")
			_, err = tx.ExecContext(ctx, `INSERT INTO order_refunds
                (order_id,request_id,state,reason,was_paused,live,amount_minor,created_at,updated_at)
                VALUES ($1,$2,'requested',$3,$4,$5,$6,$7,$7)`, order, request, in.Reason, sub.Paused, source.PaymentLive, o.AmountMinor, now.Unix())
			if err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, `UPDATE subscriptions SET paused=true,refund_hold=true,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, sub.ID); err != nil {
				return err
			}
			if sub.XuiDelivery {
				if err = requestSync(ctx, tx, sub.ID, true); err != nil {
					return err
				}
			}
			action = "refund.requested"
		case "approve", "reject", "check":
			if !sub.RefundHold || !sub.Paused || sub.OwnerID != o.OwnerID {
				return ErrConflict
			}
			var next int64
			switch in.Action {
			case "check":
				// An operator can only re-query the persisted refund. There is
				// no transition from an ambiguous response back to submission.
				if state != "attention" {
					return ErrConflict
				}
				state, next = "verifying", now.Unix()
			case "approve":
				if state != "requested" {
					return ErrConflict
				}
				if in.ConfirmLive != live {
					return ErrDisabled
				}
				switch approvalBlock(o, sub, created) {
				case "syncing":
					return ErrConflict
				case "usage", "ineligible":
					return ErrDisabled
				}
				state, next, action = "approved", now.Unix(), "refund.approved"
			case "reject":
				if state != "requested" {
					return ErrConflict
				}
				if err = s.releaseRefund(ctx, tx, o, sub, wasPaused); err != nil {
					return err
				}
				state, action = "rejected", "refund.rejected"
			}
			_, err = tx.ExecContext(ctx, `UPDATE order_refunds SET state=$1,revision=revision+1,updated_at=$2,next_at=$3 WHERE order_id=$4`, state, now.Unix(), next, order)
			if err != nil {
				return err
			}
		default:
			return ErrInvalid
		}
		if action == "refund.requested" || action == "refund.rejected" {
			if err = inbox.Add(ctx, tx, o.OwnerID, action, order, o.PlanName); err != nil {
				return err
			}
		}
		return audit(ctx, tx, actor, order, action, in.Reason)
	})
}

// Rejecting a request never overrides a pre-existing suspension or a meter
// review. Restore the original delivery task if it stopped during the hold.
func (s *Service) releaseRefund(ctx context.Context, tx *sql.Tx, o store.Order, sub store.Subscription, wasPaused bool) error {
	paused := wasPaused || sub.UsageReview
	if _, err := tx.ExecContext(ctx, `UPDATE subscriptions SET refund_hold=false,paused=$1,updated_at=CURRENT_TIMESTAMP WHERE id=$2`, paused, sub.ID); err != nil {
		return err
	}
	if sub.XuiDelivery {
		if err := requestSync(ctx, tx, sub.ID, true); err != nil {
			return err
		}
	}
	if o.Status == "processing" || o.Status == "partial" {
		var attempt int
		if err := tx.QueryRowContext(ctx, "SELECT attempt FROM delivery_tasks WHERE order_id=$1", o.ID).Scan(&attempt); err != nil {
			return err
		}
		return s.enqueue(ctx, tx, o.ID, sub.Version, attempt, time.Time{})
	}
	return nil
}

type refundJob struct {
	refundTrade
	revision, attempts int
	submit             bool
}

// Commit the first claim before submitting. Even a crash at an unknown
// point in the HTTP request permits only a lookup under the same request ID.
func (s *Service) claimRefund(ctx context.Context, now time.Time) (refundJob, error) {
	var j refundJob
	var state string
	err := s.pool.QueryRowContext(ctx, `SELECT order_id,state,revision FROM order_refunds
        WHERE next_at>0 AND next_at<=$1 ORDER BY next_at,order_id LIMIT 1`, now.Unix()).Scan(&j.order, &state, &j.revision)
	if err != nil {
		return j, err
	}
	j.submit = state == "approved"
	err = s.pool.QueryRowContext(ctx, `UPDATE order_refunds SET state='processing',attempts=attempts+1,revision=revision+1,updated_at=$1,next_at=$2
        WHERE order_id=$3 AND revision=$4 AND next_at>0 AND next_at<=$1
        RETURNING request_id,amount_minor,live,revision,attempts`, now.Unix(), now.Add(time.Minute).Unix(), j.order, j.revision).
		Scan(&j.request, &j.amount, &j.live, &j.revision, &j.attempts)
	return j, err
}

func (s *Service) finishRefund(ctx context.Context, j refundJob, state string) error {
	return s.pool.InTx(ctx, func(tx *sql.Tx) error {
		q := s.locked(tx)
		o, err := q.LockOrder(ctx, j.order)
		if err != nil {
			return err
		}
		sub, err := q.LockSubscription(ctx, o.SubscriptionID.String)
		if err != nil {
			return err
		}
		if !sub.RefundHold || !sub.Paused || sub.OwnerID != o.OwnerID || sub.Version != 1 {
			return ErrConflict
		}
		now := time.Now()
		var next int64
		if state == "not_submitted" && j.submit {
			// Only an explicit error before the monetary operation can
			// re-open the submission path. A lost response never comes here.
			backoff := [...]time.Duration{15 * time.Second, time.Minute}
			state = "failed"
			if j.attempts >= 1 && j.attempts <= len(backoff) {
				state, next = "approved", now.Add(backoff[j.attempts-1]).Unix()
			}
		} else if state != "refunded" && state != "failed" {
			delays := [...]time.Duration{15 * time.Second, time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour}
			state = "attention"
			if j.attempts > 0 && j.attempts <= len(delays) {
				state, next = "verifying", now.Add(delays[j.attempts-1]).Unix()
			}
		}
		res, err := tx.ExecContext(ctx, `UPDATE order_refunds SET state=$1,updated_at=$2,next_at=$3,revision=revision+1
            WHERE order_id=$4 AND revision=$5 AND state='processing' AND request_id=$6`, state, now.Unix(), next, j.order, j.revision, j.request)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return err
		}
		switch state {
		case "refunded":
			if _, err = tx.ExecContext(ctx, `UPDATE subscriptions SET link_hash=NULL,link_revision=link_revision+1,
                updated_at=CURRENT_TIMESTAMP WHERE id=$1`, sub.ID); err != nil {
				return err
			}
			if sub.XuiDelivery {
				if err = requestSync(ctx, tx, sub.ID, true); err != nil {
					return err
				}
			}
		case "failed":
			if err = tx.QueryRowContext(ctx, "SELECT was_paused FROM order_refunds WHERE order_id=$1", j.order).Scan(&sub.Paused); err != nil {
				return err
			}
			if err = s.releaseRefund(ctx, tx, o, sub, sub.Paused); err != nil {
				return err
			}
		case "approved", "verifying":
			return nil
		}
		action := "refund." + state
		if state != "attention" {
			if err = inbox.Add(ctx, tx, o.OwnerID, action, o.ID, o.PlanName); err != nil {
				return err
			}
		}
		return audit(ctx, tx, "", o.ID, action, "")
	})
}

// A late usage sample or review may have arrived after approval. Keep
// checking existing submissions regardless of subsequent access changes.
func (s *Service) refundReady(ctx context.Context, j refundJob) bool {
	q := store.New(s.pool)
	o, err := q.FindOrder(ctx, j.order)
	if err != nil || !o.SubscriptionID.Valid || o.AmountMinor != j.amount {
		return false
	}
	sub, err := q.FindSubscription(ctx, o.SubscriptionID.String)
	return err == nil && sub.RefundHold && sub.Paused && !sub.XuiSyncPending && eligiblePurchase(o, sub)
}

func (s *Service) processRefund(ctx context.Context) (bool, error) {
	j, err := s.claimRefund(ctx, time.Now())
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if j.submit && !s.refundReady(ctx, j) {
		return true, s.finishRefund(ctx, j, "not_submitted")
	}
	query, cancel := context.WithTimeout(ctx, 40*time.Second)
	state, err := s.refundAlipay(query, j.refundTrade, j.submit)
	cancel()
	if errors.Is(err, errRefundNotSubmitted) && j.submit {
		state = "not_submitted"
	} else if err != nil {
		state = "verifying"
	}
	if ctx.Err() != nil {
		return true, ctx.Err()
	}
	return true, s.finishRefund(ctx, j, state)
}

func (s *Service) RunRefunds(ctx context.Context) {
	for ctx.Err() == nil {
		more, err := s.processRefund(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Warn("refund verification deferred")
		}
		if more && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}
