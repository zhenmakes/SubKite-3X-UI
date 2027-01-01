// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

// Package reminders coordinates optional inbox and email notifications.
// Account security and exception notices always use the normal inbox path.
package reminders

import (
	"context"

	"subkite.local/subscriptions/internal/store"
)

type Channels struct {
	Inbox, Email bool
}

type Preferences struct {
	Revision                                 int
	EmailAvailable, EmailVerified            bool
	Expiry, Usage, Ticket, Payment, Delivery Channels
}

type recipient struct {
	Preferences
	email  string
	active bool
}

func Load(ctx context.Context, q store.DBTX, owner string) (Preferences, error) {
	r, err := lookup(ctx, q, owner)
	return r.Preferences, err
}

func lookup(ctx context.Context, q store.DBTX, owner string) (recipient, error) {
	var r recipient
	err := q.QueryRowContext(ctx, `SELECT u.email, u.role='user' AND u.disabled_at IS NULL,
		u.email_verified_at IS NOT NULL, s.smtp_enabled, COALESCE(p.revision,1),
		COALESCE(p.expiry_inbox,true),COALESCE(p.expiry_email,false),
		COALESCE(p.usage_inbox,true),COALESCE(p.usage_email,false),
		COALESCE(p.ticket_inbox,true),COALESCE(p.ticket_email,false),
		COALESCE(p.payment_inbox,true),COALESCE(p.payment_email,false),
		COALESCE(p.delivery_inbox,true),COALESCE(p.delivery_email,false)
		FROM users u CROSS JOIN site_settings s LEFT JOIN notification_preferences p ON p.owner_id=u.id
		WHERE u.id=$1 AND s.id=1`, owner).Scan(&r.email, &r.active, &r.EmailVerified, &r.EmailAvailable, &r.Revision,
		&r.Expiry.Inbox, &r.Expiry.Email, &r.Usage.Inbox, &r.Usage.Email, &r.Ticket.Inbox, &r.Ticket.Email,
		&r.Payment.Inbox, &r.Payment.Email, &r.Delivery.Inbox, &r.Delivery.Email)
	return r, err
}

// Use an explicit allowlist so new internal events never become mail by accident.
func (r recipient) channels(kind string) (string, Channels) {
	switch kind {
	case "subscription.expiry_7", "subscription.expiry_3", "subscription.expiry_1":
		return "expiry", r.Expiry
	case "subscription.usage_80", "subscription.usage_90", "subscription.exhausted":
		return "usage", r.Usage
	case "ticket.replied", "ticket.closed":
		return "ticket", r.Ticket
	case "payment.applied":
		return "payment", r.Payment
	case "delivery.delivered":
		return "delivery", r.Delivery
	}
	return "", Channels{}
}

func (r recipient) canMail(c Channels) bool {
	return c.Email && r.active && r.EmailAvailable && r.EmailVerified
}
