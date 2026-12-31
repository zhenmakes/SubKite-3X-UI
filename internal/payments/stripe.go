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
	Sandbox          bool
	HasWebhookSecret bool
	encrypted        []byte
}

func (s StripeSettings) HasKey() bool { return len(s.encrypted) != 0 }

const selectStripeSettings = "SELECT revision,enabled,sandbox,has_webhook,credentials FROM stripe_settings"

func readStripe(row *sql.Row) (StripeSettings, error) {
	var s StripeSettings
	err := row.Scan(&s.Revision, &s.Enabled, &s.Sandbox, &s.HasWebhookSecret, &s.encrypted)
	return s, err
}

func StripeLatest(ctx context.Context, db store.DBTX) (StripeSettings, error) {
	return readStripe(db.QueryRowContext(ctx, selectStripeSettings+" ORDER BY revision DESC LIMIT 1"))
}

func (s StripeSettings) Alternate(ctx context.Context, db store.DBTX) (StripeSettings, error) {
	other, err := readStripe(db.QueryRowContext(ctx, selectStripeSettings+
		" WHERE revision<$1 AND sandbox<>$2 ORDER BY revision DESC LIMIT 1", s.Revision, s.Sandbox))
	if errors.Is(err, sql.ErrNoRows) {
		return StripeSettings{Sandbox: !s.Sandbox}, nil
	}
	return other, err
}

func StripeEnabled(ctx context.Context, db store.DBTX, liveOnly bool) (bool, error) {
	var enabled bool
	err := db.QueryRowContext(ctx, "SELECT enabled AND (NOT $1 OR NOT sandbox) FROM stripe_settings ORDER BY revision DESC LIMIT 1", liveOnly).Scan(&enabled)
	return enabled, err
}

// StripeCurrent selects credentials for a new attempt. Store the revision
// before sending the first request so retries can use the same account.
func StripeCurrent(ctx context.Context, db store.DBTX, secret []byte) (int, *stripe.Client, error) {
	s, err := StripeLatest(ctx, db)
	if err != nil {
		return 0, nil, err
	}
	client, err := s.Client(secret)
	return s.Revision, client, err
}

// StripeByRevision preserves the account and signing secret of an existing
// attempt across subsequent credential changes and channel deactivation.
func StripeByRevision(ctx context.Context, db store.DBTX, secret []byte, revision int) (*stripe.Client, error) {
	s, err := readStripe(db.QueryRowContext(ctx, selectStripeSettings+" WHERE revision=$1", revision))
	if err != nil {
		return nil, err
	}
	return s.Client(secret)
}

type stripeKeys struct {
	APIKey, WebhookSecret string
}

func (s StripeSettings) binding() []byte {
	return fmt.Appendf(nil, "%d/%t/%t", s.Revision, s.Enabled, s.HasWebhookSecret)
}

func (s StripeSettings) open(secret []byte) (stripeKeys, error) {
	var k stripeKeys
	box, err := secretbox.New(secret, credentialPurpose("stripe", s.Sandbox))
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

func (s StripeSettings) Client(secret []byte) (*stripe.Client, error) {
	if !s.Enabled {
		return nil, ErrDisabled
	}
	k, err := s.open(secret)
	if err != nil {
		return nil, err
	}
	return stripe.New(stripe.Config{APIKey: k.APIKey, WebhookSecret: k.WebhookSecret, Live: !s.Sandbox})
}

var (
	stripeTestKey     = regexp.MustCompile(`^[rs]k_test_[A-Za-z0-9_-]{12,}$`)
	stripeLiveKey     = regexp.MustCompile(`^[rs]k_live_[A-Za-z0-9_-]{12,}$`)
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
		if old.Sandbox != s.Sandbox {
			return Invalid("请使用当前环境的 Stripe 密钥")
		}
		var err error
		previous, err = old.open(secret)
		if err != nil {
			return err
		}
	}
	k := previous
	if body.APIKey != nil {
		k.APIKey = *body.APIKey
		if len(k.APIKey) > 512 || (s.Sandbox && !stripeTestKey.MatchString(k.APIKey)) || (!s.Sandbox && !stripeLiveKey.MatchString(k.APIKey)) {
			return Invalid("请填写与当前环境匹配的 Stripe API 密钥")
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
	if s.Enabled && !s.Sandbox && !s.HasWebhookSecret {
		return Invalid("启用 Stripe 正式支付需配置 Webhook 签名密钥")
	}
	if k.APIKey == "" {
		if s.Enabled || s.HasWebhookSecret {
			return Invalid("首次配置请填写 Stripe API 密钥")
		}
		return nil
	}
	box, err := secretbox.New(secret, credentialPurpose("stripe", s.Sandbox))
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
	sandbox, err := paymentEnvironment(old.Sandbox, body.Enabled, body.Sandbox, body.ConfirmLive)
	if err != nil {
		return StripeSettings{}, err
	}
	next := StripeSettings{Revision: old.Revision + 1, Enabled: body.Enabled, Sandbox: sandbox}
	if old.Sandbox != sandbox {
		if old.HasKey() {
			previous, err := old.open(secret)
			if err != nil {
				return StripeSettings{}, err
			}
			if previous.inReason(body.Reason) {
				return StripeSettings{}, Invalid("操作原因中请勿填写密钥")
			}
		}
		old, err = old.Alternate(ctx, tx)
		if err != nil {
			return StripeSettings{}, err
		}
	}
	if err := next.seal(secret, old, body); err != nil {
		return StripeSettings{}, err
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO stripe_settings(revision,enabled,sandbox,has_webhook,credentials)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT (revision) DO NOTHING RETURNING revision`,
		next.Revision, next.Enabled, next.Sandbox, next.HasWebhookSecret, next.encrypted).Scan(&next.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return StripeSettings{}, ErrConflict
	}
	return next, err
}
