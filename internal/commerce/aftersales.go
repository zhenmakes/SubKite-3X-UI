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
	"strings"
	"time"
	"unicode/utf8"

	"subkite.local/subscriptions/internal/store"
)

type AfterSales struct {
	CanRequestRefund, CanCompensate bool
	Refund                          *RefundInfo
	Compensations                   []CompensationInfo
}

type RefundInfo struct {
	State, Access, Reason, Currency string
	ApprovalBlock                   string
	Revision                        int
	AmountMinor                     int64
	CreatedAt, UpdatedAt            time.Time
}

type CompensationInfo struct {
	State, Reason string
	Days          int
	QuotaBytes    int64
	CreatedAt     time.Time
}

type RefundInput struct {
	Action, Reason string
	Revision       int
	ConfirmLive    bool
}

type CompensationInput struct {
	RequestID, Reason string
	Days              int
	QuotaBytes        int64
}

func validSalesReason(text string) bool {
	n := utf8.RuneCountInString(text)
	return n >= 2 && n <= 256 && utf8.ValidString(text) && !strings.ContainsAny(text, "\x00\r\n")
}

// Orders and their subscriptions are locked in the same order as delivery.
// A customer can only access their own order. Support sessions do not have
// the administrator role, even when the account has a customer session too.
func (s *Service) afterScope(ctx context.Context, tx *sql.Tx, actor string, o store.Order, admin bool) error {
	role := "user"
	if admin {
		role = "admin"
	} else if actor != o.OwnerID {
		return sql.ErrNoRows
	}
	var one int
	return tx.QueryRowContext(ctx, s.pool.ForShare("SELECT 1 FROM users WHERE id=$1 AND role=$2 AND disabled_at IS NULL"), actor, role).Scan(&one)
}

func eligiblePurchase(o store.Order, sub store.Subscription) bool {
	return o.Kind == "purchase" && o.PaidAt.Valid && !o.GrantedAt.Valid && !o.LegacyPayment &&
		o.ReviewPending == 0 && o.ReviewReturned == 0 && o.Currency == "CNY" && o.AmountMinor > 0 &&
		o.SubscriptionID.Valid && sub.ID == o.SubscriptionID.String && sub.OwnerID == o.OwnerID &&
		sub.Version == 1 && sub.UsedBytes == 0 && !sub.UsageReview && sub.ResetPreviousQuota == 0
}

func approvalBlock(o store.Order, sub store.Subscription, created int64) string {
	if sub.UsedBytes > 0 {
		return "usage"
	}
	if !sub.RefundHold || !sub.Paused || !eligiblePurchase(o, sub) {
		return "ineligible"
	}
	// The hold requests a fresh reading even if the previous sample was
	// taken in the same second as the application.
	if sub.XuiDelivery && (sub.XuiSyncPending || sub.ExpiresAt.Valid && (!sub.UsageAt.Valid || sub.UsageAt.Time.Unix() < created)) {
		return "syncing"
	}
	return ""
}

func refundEligible(ctx context.Context, q store.DBTX, o store.Order, sub store.Subscription, now time.Time) (bool, error) {
	if !eligiblePurchase(o, sub) || sub.RefundHold {
		return false, nil
	}
	// An open renewal or add-on might already be in a checkout. A later
	// receipt on a closed order still follows the normal review path.
	var ok bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(
        SELECT 1 FROM alipay_attempts a JOIN payment_events p ON p.order_id=a.order_id
        WHERE a.order_id=$1 AND p.result='applied' AND p.amount_minor=$2 AND p.currency='CNY')
        AND NOT EXISTS(SELECT 1 FROM orders n WHERE n.target_id=$3 AND n.status='pending' AND n.pay_before>$4)`,
		o.ID, o.AmountMinor, sub.ID, now.UTC()).Scan(&ok)
	return ok, err
}

func (s *Service) compensationEligible(ctx context.Context, q store.DBTX, o store.Order, sub store.Subscription, now time.Time) (bool, error) {
	ok := o.Status == "delivered" && !o.LegacyPayment && o.ReviewPending == 0 && o.SubscriptionID.Valid &&
		sub.ID == o.SubscriptionID.String && o.OwnerID == sub.OwnerID && !sub.RefundHold && !sub.Paused &&
		!sub.UsageReview && !sub.XuiSyncPending && sub.ResetPreviousQuota == 0 && !resetDue(sub, now) &&
		sub.DeliveredVersion == sub.Version && sub.ExpiresAt.Valid && sub.ExpiresAt.Time.After(now)
	if !ok || sub.XuiDelivery && !s.samePanel(sub.LineSnapshot, sub.AutoDelivery) {
		return false, nil
	}
	// A pending version would prevent the normal settlement of a paid
	// renewal or top-up. Let the open checkout finish or expire first.
	err := q.QueryRowContext(ctx, `SELECT disabled_at IS NULL AND NOT EXISTS (
		SELECT 1 FROM orders WHERE target_id=$2 AND status='pending' AND pay_before>$3)
		FROM users WHERE id=$1`, sub.OwnerID, sub.ID, now.UTC()).Scan(&ok)
	return ok, err
}

func (s *Service) AfterSales(ctx context.Context, actor, order string, admin bool) (AfterSales, error) {
	var out AfterSales
	q := store.New(s.pool)
	o, err := q.FindOrder(ctx, order)
	if err != nil {
		return out, err
	}
	if admin {
		var one int
		if err = s.pool.QueryRowContext(ctx, "SELECT 1 FROM users WHERE id=$1 AND role='admin' AND disabled_at IS NULL", actor).Scan(&one); err != nil {
			return out, err
		}
	} else if o.OwnerID != actor {
		return out, sql.ErrNoRows
	}
	out.Compensations = []CompensationInfo{}
	if !o.SubscriptionID.Valid {
		return out, nil
	}
	sub, err := q.FindSubscription(ctx, o.SubscriptionID.String)
	if err != nil {
		return out, err
	}
	if sub.OwnerID != o.OwnerID {
		return out, ErrConflict
	}
	var info RefundInfo
	var created, updated int64
	err = s.pool.QueryRowContext(ctx, `SELECT state,revision,amount_minor,created_at,updated_at,reason FROM order_refunds WHERE order_id=$1`, order).
		Scan(&info.State, &info.Revision, &info.AmountMinor, &created, &updated, &info.Reason)
	now := time.Now().UTC()
	if errors.Is(err, sql.ErrNoRows) {
		out.CanRequestRefund, err = refundEligible(ctx, s.pool, o, sub, now)
		if err != nil {
			return out, err
		}
	} else if err != nil {
		return out, err
	} else {
		info.CreatedAt, info.UpdatedAt = time.Unix(created, 0).UTC(), time.Unix(updated, 0).UTC()
		info.Currency = o.Currency
		if admin && info.State == "requested" {
			info.ApprovalBlock = approvalBlock(o, sub, created)
		}
		if !admin {
			info.Reason = ""
		}
		switch info.State {
		case "rejected", "failed":
			info.Access = "unchanged"
		case "refunded":
			info.Access = "revoked"
			if sub.XuiDelivery && sub.XuiSyncPending {
				info.Access = "revoking"
			}
		default:
			info.Access = "frozen"
		}
		out.Refund = &info
	}
	if admin {
		out.CanCompensate, err = s.compensationEligible(ctx, s.pool, o, sub, now)
		if err != nil {
			return out, err
		}
	}
	rows, err := s.pool.QueryContext(ctx, `SELECT days,quota_bytes,created_at,reason,applied FROM compensations WHERE order_id=$1 ORDER BY version DESC`, order)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var c CompensationInfo
		var applied bool
		if err = rows.Scan(&c.Days, &c.QuotaBytes, &created, &c.Reason, &applied); err != nil {
			return out, err
		}
		c.CreatedAt = time.Unix(created, 0).UTC()
		if !admin {
			c.Reason = ""
		}
		c.State = "pending"
		if applied {
			c.State = "applied"
		} else if sub.ExpiresAt.Valid && !now.Before(sub.ExpiresAt.Time) {
			c.State = "expired"
		}
		out.Compensations = append(out.Compensations, c)
	}
	return out, rows.Err()
}
