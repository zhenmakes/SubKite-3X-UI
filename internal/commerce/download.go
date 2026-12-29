// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"time"

	"subkite.local/subscriptions/internal/inbox"
	"subkite.local/subscriptions/internal/lines"
	"subkite.local/subscriptions/internal/store"
)

func readyLines(snapshot string) ([]lines.Item, error) {
	items, err := lines.Decode(snapshot)
	if err != nil {
		return nil, ErrUnavailable
	}
	for _, item := range items {
		if item.Status != "ready" {
			return nil, ErrUnavailable
		}
	}
	return items, nil
}

// Issue always rotates the previous URL. Only the digest is persisted.
func (s *Service) Issue(ctx context.Context, owner, id string) (string, error) {
	var secret [32]byte
	rand.Read(secret[:])
	hash := sha256.Sum256(secret[:])
	err := s.pool.InTx(ctx, func(tx *sql.Tx) error {
		sub, e := s.locked(tx).LockSubscription(ctx, id)
		if e != nil {
			return e
		}
		if sub.OwnerID != owner {
			return sql.ErrNoRows
		}
		if SubscriptionStatus(sub, time.Now()) != "active" {
			return ErrDisabled
		}
		if _, e = readyLines(sub.LineSnapshot); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, "UPDATE subscriptions SET link_hash=$2 WHERE id=$1", id, hash[:]); e != nil {
			return e
		}
		if e = inbox.Add(ctx, tx, sub.OwnerID, "subscription.link", sub.ID, sub.PlanName); e != nil {
			return e
		}
		return audit(ctx, tx, owner, id, "subscription.link_issued", "")
	})
	if err != nil {
		return "", err
	}
	return "/sub/" + base64.RawURLEncoding.EncodeToString(secret[:]), nil
}

func (s *Service) Download(ctx context.Context, token string) (store.Subscription, error) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(raw) != 32 {
		return store.Subscription{}, sql.ErrNoRows
	}
	digest := sha256.Sum256(raw)
	sub, err := store.New(s.pool).SubscriptionByLink(ctx, digest[:])
	if err != nil {
		return sub, err
	}
	if SubscriptionStatus(sub, time.Now()) != "active" {
		return sub, sql.ErrNoRows
	}
	items, err := readyLines(sub.LineSnapshot)
	if err != nil {
		return sub, err
	}
	applied, err := s.panel.Check(ctx, lineTargets(sub, items))
	if err != nil {
		return sub, err
	}
	if len(applied) != len(items) {
		return sub, ErrUnavailable
	}
	for _, item := range items {
		if !applied[item.Code] {
			return sub, ErrUnavailable
		}
	}
	return sub, nil
}
