// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package payments

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/zhenmakes/paykoi/stripe"

	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/secretbox"
	"subkite.local/subscriptions/internal/store"
)

type StripeSettings struct {
	Revision         int
	Enabled          bool
	HasWebhookSecret bool
	encrypted        []byte
}

func (s StripeSettings) HasKey() bool { return len(s.encrypted) != 0 }

const selectStripeSettings = "SELECT revision,enabled,has_webhook,credentials FROM stripe_settings"

func readStripe(row *sql.Row) (StripeSettings, error) {
	var s StripeSettings
	err := row.Scan(&s.Revision, &s.Enabled, &s.HasWebhookSecret, &s.encrypted)
	return s, err
}

func StripeLatest(ctx context.Context, db store.DBTX) (StripeSettings, error) {
	return readStripe(db.QueryRowContext(ctx, selectStripeSettings+" ORDER BY revision DESC LIMIT 1"))
}

func StripeEnabled(ctx context.Context, db store.DBTX) (bool, error) {
	var enabled bool
	err := db.QueryRowContext(ctx, "SELECT enabled FROM stripe_settings ORDER BY revision DESC LIMIT 1").Scan(&enabled)
	return enabled, err
}

// StripeCurrent selects credentials for a new attempt. Store the revision
// before sending the first request so retries can use the same account.
func StripeCurrent(ctx context.Context, db store.DBTX, secret []byte) (int, *stripe.Client, error) {
	s, err := StripeLatest(ctx, db)
	if err != nil {
		return 0, nil, err
	}
	client, err := s.client(secret)
	return s.Revision, client, err
}

// StripeByRevision preserves the account and signing secret of an existing
// attempt across subsequent credential changes and channel deactivation.
func StripeByRevision(ctx context.Context, db store.DBTX, secret []byte, revision int) (*stripe.Client, error) {
	s, err := readStripe(db.QueryRowContext(ctx, selectStripeSettings+" WHERE revision=$1", revision))
	if err != nil {
		return nil, err
	}
	return s.client(secret)
}

type stripeKeys struct {
	APIKey, WebhookSecret string
}

func (s StripeSettings) binding() []byte {
	return fmt.Appendf(nil, "%d/%t/%t", s.Revision, s.Enabled, s.HasWebhookSecret)
}

func (s StripeSettings) open(secret []byte) (stripeKeys, error) {
	var k stripeKeys
	box, err := secretbox.New(secret, "stripe-sandbox")
	if err != nil {
		return k, err
	}
	raw, err := box.Open(nil, nil, s.encrypted, s.binding())
	if err != nil {
		return k, err
	}
	defer clear(raw)
	err = json.Unmarshal(raw, &k)
	return k, err
}

func (s StripeSettings) client(secret []byte) (*stripe.Client, error) {
	if !s.Enabled {
		return nil, ErrDisabled
	}
	k, err := s.open(secret)
	if err != nil {
		return nil, err
	}
	return stripe.New(stripe.Config{APIKey: k.APIKey, WebhookSecret: k.WebhookSecret})
}

var (
	stripeTestKey     = regexp.MustCompile(`^[rs]k_test_[A-Za-z0-9_-]{12,}$`)
	stripeEndpointKey = regexp.MustCompile(`^whsec_[A-Za-z0-9_-]{12,}$`)
	stripeKeyPrefix   = regexp.MustCompile(`(?i)[srp]k_(?:live|test)_|whsec_`)
)

// Also check fragments pasted without their identifying prefix, including
// credentials about to be replaced or removed in the same edit.
func (k stripeKeys) inReason(reason string) bool {
	const size = 8
	for i := 0; i+size <= len(reason); i++ {
		part := reason[i : i+size]
		if strings.Contains(k.APIKey, part) || strings.Contains(k.WebhookSecret, part) {
			return true
		}
	}
	return false
}

func (s *StripeSettings) seal(secret []byte, old StripeSettings, body contract.UpdateStripeSettings) error {
	var previous stripeKeys
	if old.HasKey() {
		var err error
		previous, err = old.open(secret)
		if err != nil {
			return err
		}
	}
	k := previous
	if body.APIKey != nil {
		k.APIKey = *body.APIKey
		if len(k.APIKey) > 512 || !stripeTestKey.MatchString(k.APIKey) {
			return Invalid("请填写有效的 Stripe 测试 API 密钥")
		}
		if old.HasWebhookSecret && body.WebhookSecret == nil {
			return Invalid("更换 API 密钥时，请重新填写或明确移除 Webhook 签名密钥")
		}
	}
	if body.WebhookSecret != nil {
		k.WebhookSecret = *body.WebhookSecret
		if k.WebhookSecret != "" && (len(k.WebhookSecret) > 512 || !stripeEndpointKey.MatchString(k.WebhookSecret)) {
			return Invalid("请填写有效的 Stripe Webhook 签名密钥")
		}
	}
	if stripeKeyPrefix.MatchString(body.Reason) || previous.inReason(body.Reason) || k.inReason(body.Reason) {
		return Invalid("操作原因中请勿填写密钥")
	}
	s.HasWebhookSecret = k.WebhookSecret != ""
	if k.APIKey == "" {
		if s.Enabled || s.HasWebhookSecret {
			return Invalid("首次配置请填写 Stripe 测试 API 密钥")
		}
		return nil
	}
	box, err := secretbox.New(secret, "stripe-sandbox")
	if err != nil {
		return err
	}
	raw, err := json.Marshal(k)
	if err != nil {
		return err
	}
	defer clear(raw)
	s.encrypted = box.Seal(nil, nil, raw, s.binding())
	return nil
}

// SaveStripe appends one immutable revision in the administrator's audit
// transaction. Concurrent edits of the same revision cannot both succeed.
func SaveStripe(ctx context.Context, tx *sql.Tx, secret []byte, body contract.UpdateStripeSettings) (StripeSettings, error) {
	if body.Revision < 1 {
		return StripeSettings{}, Invalid("请提交有效的配置版本")
	}
	old, err := StripeLatest(ctx, tx)
	if err != nil {
		return StripeSettings{}, err
	}
	if body.Revision != old.Revision {
		return StripeSettings{}, ErrConflict
	}
	next := StripeSettings{Revision: old.Revision + 1, Enabled: body.Enabled}
	if err := next.seal(secret, old, body); err != nil {
		return StripeSettings{}, err
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO stripe_settings(revision,enabled,has_webhook,credentials)
		VALUES ($1,$2,$3,$4) ON CONFLICT (revision) DO NOTHING RETURNING revision`,
		next.Revision, next.Enabled, next.HasWebhookSecret, next.encrypted).Scan(&next.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return StripeSettings{}, ErrConflict
	}
	return next, err
}
