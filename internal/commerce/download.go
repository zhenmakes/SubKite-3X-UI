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
	"encoding/base64"
	"github.com/jackc/pgx/v5"
	"subkite.local/subscriptions/internal/store"
	"time"
)

// Issue always rotates the previous URL. Only the digest is persisted.
func (s *Service) Issue(ctx context.Context, owner, id string) (string, error) {
	var secret [32]byte
	rand.Read(secret[:])
	hash := sha256.Sum256(secret[:])
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		sub, e := store.New(tx).LockSubscription(ctx, id)
		if e != nil {
			return e
		}
		if sub.OwnerID != owner {
			return pgx.ErrNoRows
		}
		if SubscriptionStatus(sub, time.Now()) != "active" {
			return ErrDisabled
		}
		if _, e = tx.Exec(ctx, "UPDATE subscriptions SET link_hash=$2 WHERE id=$1", id, hash[:]); e != nil {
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
		return store.Subscription{}, pgx.ErrNoRows
	}
	digest := sha256.Sum256(raw)
	sub, err := store.New(s.pool).SubscriptionByLink(ctx, digest[:])
	if err != nil {
		return sub, err
	}
	if SubscriptionStatus(sub, time.Now()) != "active" {
		return sub, pgx.ErrNoRows
	}
	var count int
	err = s.pool.QueryRow(ctx, `SELECT count(*) FROM demo_bindings WHERE subscriber=$1 AND version=$2
   AND quota_bytes=$3 AND expires_at=$4`, sub.ID, sub.Version, sub.QuotaBytes, sub.ExpiresAt).Scan(&count)
	if err != nil {
		return sub, err
	}
	if count != 2 {
		return sub, ErrUnavailable
	}
	return sub, nil
}
