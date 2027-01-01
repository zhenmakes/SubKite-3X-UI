// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package reminders

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"

	"subkite.local/subscriptions/internal/inbox"
	"subkite.local/subscriptions/internal/store"
)

// Message is restricted to a short, server-generated summary. No ticket
// text, checkout data, credentials or subscription links enter a template.
type Message struct {
	To, Kind, Detail string
	Expires          int64
}

func addressKey(id, address string) string {
	h := sha256.Sum256([]byte(id + "\x00" + address))
	return hex.EncodeToString(h[:])
}

// Emit uses the caller's transaction. Boundary identifies a particular
// subscription window, order transition or staff reply, never a worker run.
func Emit(ctx context.Context, tx *sql.Tx, owner, kind, resourceID, label, boundary string, now time.Time) error {
	return emit(ctx, tx, owner, kind, resourceID, label, boundary, now, sql.NullTime{})
}

func emit(ctx context.Context, tx *sql.Tx, owner, kind, resourceID, label, boundary string, now time.Time, expiry sql.NullTime) error {
	// Insert before reading preferences. PostgreSQL takes a key-share lock
	// on the owner for this foreign key, serializing with the preference
	// editor's FOR UPDATE. SQLite already holds its writer lock. A concurrent
	// opt-out must either be visible here or retire this event after commit.
	id := uuid.NewString()
	res, err := tx.ExecContext(ctx, `INSERT INTO reminder_events
		(id,owner_id,kind,resource_id,boundary,created_at,expires_at,target_expiry)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT(owner_id,kind,resource_id,boundary) DO NOTHING`,
		id, owner, kind, resourceID, boundary, now.Unix(), now.Add(24*time.Hour).Unix(), expiry)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return err
	}
	r, err := lookup(ctx, tx, owner)
	if err != nil {
		return err
	}
	category, channels := r.channels(kind)
	if category == "" {
		return errors.New("unknown reminder kind")
	}
	if r.canMail(channels) {
		if _, err = tx.ExecContext(ctx, "UPDATE reminder_events SET mail_pending=true,recipient_hash=$2 WHERE id=$1", id, addressKey(id, r.email)); err != nil {
			return err
		}
	}
	if !channels.Inbox || !r.active {
		return nil
	}
	return inbox.Add(ctx, tx, owner, kind, resourceID, label)
}

// Current is called before building the encrypted message and before every
// SMTP attempt. The same address must still be verified and opted in.
func Current(ctx context.Context, q store.DBTX, id string, now time.Time) (Message, bool, error) {
	var owner, kind, resource, boundary, target string
	var m Message
	err := q.QueryRowContext(ctx, `SELECT owner_id,kind,resource_id,boundary,recipient_hash,expires_at
		FROM reminder_events WHERE id=$1`, id).Scan(&owner, &kind, &resource, &boundary, &target, &m.Expires)
	if errors.Is(err, sql.ErrNoRows) {
		return Message{}, false, nil
	}
	if err != nil || m.Expires <= now.Unix() || target == "" {
		return Message{}, false, err
	}
	r, err := lookup(ctx, q, owner)
	if errors.Is(err, sql.ErrNoRows) {
		return Message{}, false, nil
	}
	if err != nil {
		return Message{}, false, err
	}
	category, channels := r.channels(kind)
	if !r.canMail(channels) || target != addressKey(id, r.email) {
		return Message{}, false, nil
	}
	m.Kind, m.To = category, r.email
	switch category {
	case "usage", "expiry":
		var sub store.Subscription
		sub, err = store.New(q).FindSubscription(ctx, resource)
		if err == nil && sub.OwnerID == owner && eligible(sub, now) {
			if category == "expiry" && expiryKind(sub.ExpiresAt.Time, now) == kind && expiryBoundary(sub) == boundary {
				m.Detail = fmt.Sprintf("订阅「%s」将于 %s UTC 到期。如需继续使用，请在到期前登录用户中心查看续费选项。", sub.PlanName, sub.ExpiresAt.Time.UTC().Format("2006-01-02 15:04"))
			}
			if category == "usage" && !sub.UsageReview && !sub.XuiSyncPending && !resetPending(sub, now) &&
				usageKind(sub, sub.UsedBytes) == kind && usageBoundary(sub) == boundary {
				level := map[string]string{"subscription.usage_80": "已使用至少 80%", "subscription.usage_90": "已使用至少 90%", "subscription.exhausted": "已用尽"}[kind]
				m.Detail = fmt.Sprintf("订阅「%s」的本期流量%s。请登录用户中心查看剩余额度和可用选项。", sub.PlanName, level)
			}
		}
	case "ticket":
		messageID, e := strconv.ParseInt(boundary, 10, 64)
		if e != nil {
			return Message{}, false, nil
		}
		var valid bool
		err = q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM ticket_messages m JOIN tickets t ON t.id=m.ticket_id
			WHERE m.id=$1 AND m.staff AND t.id=$2 AND t.owner_id=$3 AND 'ticket.'||m.kind=$4)`,
			messageID, resource, owner, kind).Scan(&valid)
		if valid {
			m.Detail = "客服已回复你的工单，请登录用户中心查看回复。"
			if kind == "ticket.closed" {
				m.Detail = "客服已关闭你的工单，请登录用户中心查看处理结果。"
			}
		}
	case "payment", "delivery":
		var order store.Order
		order, err = store.New(q).FindOrder(ctx, resource)
		if err == nil && order.OwnerID == owner {
			source, e := store.New(q).OrderPayment(ctx, resource)
			if e != nil {
				return Message{}, false, e
			}
			if source.RefundState != "" && source.RefundState != "rejected" && source.RefundState != "failed" {
				return Message{}, false, nil
			}
			if category == "payment" && order.PaidAt.Valid {
				switch {
				case source.Provider == "":
					m.Detail = "订单付款记录已更新，请登录用户中心核对付款情况和交付进度。"
				case source.PaymentLive:
					m.Detail = "订单付款已确认，请登录用户中心查看订单及交付进度。"
				default:
					m.Detail = "沙箱订单已确认测试付款，不涉及实际扣款。请登录用户中心查看订单及交付进度。"
				}
			}
			if category == "delivery" && order.Status == "delivered" {
				switch {
				case order.AutoDelivery:
					m.Detail = "订单已交付，请登录用户中心查看订阅。"
				case order.XuiDelivery:
					m.Detail = "订单已完成测试交付，请登录用户中心查看订阅。"
				default:
					m.Detail = "订单已完成模拟交付，请登录用户中心查看订阅。"
				}
			}
		}
	}
	if errors.Is(err, sql.ErrNoRows) {
		return Message{}, false, nil
	}
	if err != nil || m.Detail == "" {
		return Message{}, false, err
	}
	return m, true, nil
}
