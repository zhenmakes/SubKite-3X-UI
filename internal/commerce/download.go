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
	"errors"
	"math"
	"time"

	"subkite.local/subscriptions/internal/inbox"
	"subkite.local/subscriptions/internal/lines"
	"subkite.local/subscriptions/internal/store"
)

var ErrLinkConflict = errors.New("download link revision changed")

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

// Check ownership before comparing revisions to avoid exposing another
// user's link state. The subscription lock serializes rotation and revocation.
func (s *Service) lockLink(ctx context.Context, tx *sql.Tx, owner, id string, revision *int64) (store.Subscription, error) {
	sub, err := s.locked(tx).LockSubscription(ctx, id)
	if err != nil {
		return store.Subscription{}, err
	}
	if sub.OwnerID != owner {
		return store.Subscription{}, sql.ErrNoRows
	}
	if revision != nil && sub.LinkRevision != *revision {
		return store.Subscription{}, ErrLinkConflict
	}
	return sub, nil
}

// Issue always rotates the previous URL. Only the digest is persisted.
func (s *Service) Issue(ctx context.Context, owner, id string) (string, error) {
	return s.issue(ctx, owner, id, nil)
}

// IssueAtRevision rejects a stale rotation request. Zero is the initial
// revision for subscriptions which have never had a download link.
func (s *Service) IssueAtRevision(ctx context.Context, owner, id string, revision int64) (string, error) {
	if revision < 0 {
		return "", ErrInvalid
	}
	return s.issue(ctx, owner, id, &revision)
}

func (s *Service) issue(ctx context.Context, owner, id string, revision *int64) (string, error) {
	var secret [32]byte
	rand.Read(secret[:])
	hash := sha256.Sum256(secret[:])
	err := s.pool.InTx(ctx, func(tx *sql.Tx) error {
		sub, e := s.lockLink(ctx, tx, owner, id, revision)
		if e != nil {
			return e
		}
		if sub.LinkRevision == math.MaxInt64 {
			return ErrLinkConflict
		}
		if SubscriptionStatus(sub, time.Now()) != "active" || resetDue(sub, time.Now()) || (sub.XuiDelivery && (!s.samePanel(sub.LineSnapshot, sub.AutoDelivery) || sub.XuiSyncPending || sub.UsageReview)) {
			return ErrDisabled
		}
		if _, e = readyLines(sub.LineSnapshot); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, "UPDATE subscriptions SET link_hash=$2,link_revision=link_revision+1 WHERE id=$1", id, hash[:]); e != nil {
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

// RevokeLink works even when the subscription cannot currently be used.
// Retaining the revision makes a retry harmless until the next issuance.
func (s *Service) RevokeLink(ctx context.Context, owner, id string, revision int64) error {
	if revision <= 0 {
		return ErrInvalid
	}
	return s.pool.InTx(ctx, func(tx *sql.Tx) error {
		sub, err := s.lockLink(ctx, tx, owner, id, &revision)
		if err != nil {
			return err
		}
		if len(sub.LinkHash) == 0 {
			return nil
		}
		if _, err = tx.ExecContext(ctx, "UPDATE subscriptions SET link_hash=NULL WHERE id=$1", id); err != nil {
			return err
		}
		if err = inbox.Add(ctx, tx, owner, "subscription.link_revoked", id, sub.PlanName); err != nil {
			return err
		}
		return audit(ctx, tx, owner, id, "subscription.link_revoked", "")
	})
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
	if SubscriptionStatus(sub, time.Now()) != "active" || resetDue(sub, time.Now()) {
		return sub, sql.ErrNoRows
	}
	items, err := readyLines(sub.LineSnapshot)
	if err != nil {
		return sub, err
	}
	if sub.XuiDelivery {
		if !s.samePanel(sub.LineSnapshot, sub.AutoDelivery) || sub.XuiSyncPending || sub.UsageReview {
			return sub, ErrUnavailable
		}
		return sub, nil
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
