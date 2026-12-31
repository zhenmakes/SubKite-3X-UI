// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

// Package payments stores payment channel settings and historical credentials.
package payments

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/zhenmakes/paykoi/alipay"

	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/secretbox"
	"subkite.local/subscriptions/internal/store"
)

var (
	ErrDisabled = errors.New("payment channel disabled")
	ErrConflict = errors.New("payment settings changed")
)

// Invalid is safe to show to the administrator. SDK and database errors are not.
type Invalid string

func (e Invalid) Error() string { return string(e) }

type Settings struct {
	Revision  int
	Enabled   bool
	Sandbox   bool
	AppID     string
	SellerID  string
	encrypted []byte
}

func (s Settings) HasKeys() bool { return len(s.encrypted) != 0 }

const selectSettings = "SELECT revision,enabled,sandbox,app_id,seller_id,credentials FROM alipay_settings"

func read(row *sql.Row) (Settings, error) {
	var s Settings
	err := row.Scan(&s.Revision, &s.Enabled, &s.Sandbox, &s.AppID, &s.SellerID, &s.encrypted)
	return s, err
}

func Latest(ctx context.Context, db store.DBTX) (Settings, error) {
	return read(db.QueryRowContext(ctx, selectSettings+" ORDER BY revision DESC LIMIT 1"))
}

// Alternate reads the last configuration in the other environment as of
// this revision. Concurrent changes must not leak into an older response.
func (s Settings) Alternate(ctx context.Context, db store.DBTX) (Settings, error) {
	other, err := read(db.QueryRowContext(ctx, selectSettings+
		" WHERE revision<$1 AND sandbox<>$2 ORDER BY revision DESC LIMIT 1", s.Revision, s.Sandbox))
	if errors.Is(err, sql.ErrNoRows) {
		return Settings{Sandbox: !s.Sandbox}, nil
	}
	return other, err
}

func Enabled(ctx context.Context, db store.DBTX) (bool, error) {
	var enabled bool
	err := db.QueryRowContext(ctx, "SELECT enabled FROM alipay_settings ORDER BY revision DESC LIMIT 1").Scan(&enabled)
	return enabled, err
}

// Current is only for starting a checkout. Persist the returned revision with it.
func Current(ctx context.Context, db store.DBTX, secret []byte) (int, *alipay.Client, error) {
	s, err := Latest(ctx, db)
	if err != nil {
		return 0, nil, err
	}
	client, err := s.Client(secret)
	return s.Revision, client, err
}

// ByRevision uses the checkout's original configuration, independent of the
// current switch. Only an enabled revision could have started that checkout.
func ByRevision(ctx context.Context, db store.DBTX, secret []byte, revision int) (*alipay.Client, error) {
	s, err := read(db.QueryRowContext(ctx, selectSettings+" WHERE revision=$1", revision))
	if err != nil {
		return nil, err
	}
	return s.Client(secret)
}

type keys struct {
	PrivateKey, AlipayPublicKey string
}

func (s Settings) binding() []byte {
	return []byte(fmt.Sprintf("%d/%t/%s/%s", s.Revision, s.Enabled, s.AppID, s.SellerID))
}

func (s Settings) open(secret []byte) (keys, error) {
	var k keys
	box, err := secretbox.New(secret, credentialPurpose("alipay", s.Sandbox))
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

func (s Settings) Client(secret []byte) (*alipay.Client, error) {
	if !s.Enabled {
		return nil, ErrDisabled
	}
	k, err := s.open(secret)
	if err != nil {
		return nil, err
	}
	return s.newClient(k)
}

func (s Settings) newClient(k keys) (*alipay.Client, error) {
	env := alipay.Sandbox
	if !s.Sandbox {
		env = alipay.Production
	}
	return alipay.NewWithOptions(alipay.Config{
		AppID: s.AppID, SellerID: s.SellerID, PrivateKey: k.PrivateKey, AlipayPublicKey: k.AlipayPublicKey,
	}, alipay.Options{Environment: env})
}

func keyText(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}

var keyFragment = regexp.MustCompile(`[A-Za-z0-9+/=]{32}`)

// A single PEM line could fit into the audit reason even when a full key cannot.
func (k keys) inReason(reason string) bool {
	if strings.Contains(reason, "-----BEGIN ") || strings.Contains(reason, "-----END ") {
		return true
	}
	for _, fragment := range keyFragment.FindAllString(reason, -1) {
		if strings.Contains(k.PrivateKey, fragment) || strings.Contains(k.AlipayPublicKey, fragment) {
			return true
		}
	}
	return false
}

func (s *Settings) seal(secret []byte, old Settings, body contract.UpdateAlipaySettings) error {
	k := keys{keyText(body.PrivateKey), keyText(body.AlipayPublicKey)}
	if old.HasKeys() && old.Sandbox != s.Sandbox {
		return Invalid("请使用当前环境的支付宝密钥")
	}
	var previous keys
	if old.HasKeys() && (k.PrivateKey == "" || keyFragment.MatchString(body.Reason)) {
		var err error
		previous, err = old.open(secret)
		if err != nil {
			return err
		}
	}
	if k.inReason(body.Reason) || previous.inReason(body.Reason) || stripeKeyPrefix.MatchString(body.Reason) {
		return Invalid("操作原因中请勿填写密钥")
	}
	switch {
	case (k.PrivateKey == "") != (k.AlipayPublicKey == ""):
		return Invalid("请同时填写应用私钥和支付宝公钥")
	case k.PrivateKey == "" && !old.HasKeys():
		if !s.Enabled && s.AppID == "" && s.SellerID == "" {
			return nil
		}
		return Invalid("首次配置请填写应用私钥和支付宝公钥")
	case k.PrivateKey == "":
		if s.AppID != old.AppID || s.SellerID != old.SellerID {
			return Invalid("变更应用或商家后请重新填写应用私钥和支付宝公钥")
		}
		k = previous
	}
	if _, err := s.newClient(k); err != nil {
		return Invalid("请检查应用 ID、商家 UID、应用私钥和支付宝公钥，两个 ID 应为 1 至 32 位数字，密钥应为至少 2048 位的 RSA 密钥")
	}
	box, err := secretbox.New(secret, credentialPurpose("alipay", s.Sandbox))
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

// Save and the administrator audit record share a transaction. Two writers
// reading the same version compete for the same next revision.
func Save(ctx context.Context, tx *sql.Tx, secret []byte, body contract.UpdateAlipaySettings) (Settings, error) {
	if body.Revision < 1 {
		return Settings{}, Invalid("请提交有效的配置版本")
	}
	old, err := Latest(ctx, tx)
	if err != nil {
		return Settings{}, err
	}
	if body.Revision != old.Revision {
		return Settings{}, ErrConflict
	}
	sandbox, err := paymentEnvironment(old.Sandbox, body.Enabled, body.Sandbox, body.ConfirmLive)
	if err != nil {
		return Settings{}, err
	}
	next := Settings{
		Revision: old.Revision + 1, Enabled: body.Enabled, Sandbox: sandbox,
		AppID: strings.TrimSpace(body.AppID), SellerID: strings.TrimSpace(body.SellerID),
	}
	if old.Sandbox != sandbox {
		if old.HasKeys() && keyFragment.MatchString(body.Reason) {
			previous, err := old.open(secret)
			if err != nil {
				return Settings{}, err
			}
			if previous.inReason(body.Reason) {
				return Settings{}, Invalid("操作原因中请勿填写密钥")
			}
		}
		old, err = old.Alternate(ctx, tx)
		if err != nil {
			return Settings{}, err
		}
	}
	if err := next.seal(secret, old, body); err != nil {
		return Settings{}, err
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO alipay_settings(revision,enabled,sandbox,app_id,seller_id,credentials)
		VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (revision) DO NOTHING RETURNING revision`,
		next.Revision, next.Enabled, next.Sandbox, next.AppID, next.SellerID, next.encrypted).Scan(&next.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return Settings{}, ErrConflict
	}
	return next, err
}
