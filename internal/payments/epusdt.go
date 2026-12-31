// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package payments

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/zhenmakes/paykoi/epusdt"

	"subkite.local/subscriptions/internal/adapters/xui"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/secretbox"
	"subkite.local/subscriptions/internal/store"
)

type EpusdtSettings struct {
	Revision   int
	Enabled    bool
	GatewayURL string
	PID        string
	encrypted  []byte
}

func (s EpusdtSettings) HasSecret() bool { return len(s.encrypted) != 0 }

const selectEpusdtSettings = "SELECT revision,enabled,gateway_url,pid,secret_key FROM epusdt_settings"

func readEpusdt(row *sql.Row) (EpusdtSettings, error) {
	var s EpusdtSettings
	err := row.Scan(&s.Revision, &s.Enabled, &s.GatewayURL, &s.PID, &s.encrypted)
	return s, err
}

func EpusdtLatest(ctx context.Context, db store.DBTX) (EpusdtSettings, error) {
	return readEpusdt(db.QueryRowContext(ctx, selectEpusdtSettings+" ORDER BY revision DESC LIMIT 1"))
}

// EpusdtByRevision selects the merchant and key bound to the original
// checkout, even if the channel has since been disabled.
func EpusdtByRevision(ctx context.Context, db store.DBTX, revision int) (EpusdtSettings, error) {
	return readEpusdt(db.QueryRowContext(ctx, selectEpusdtSettings+" WHERE revision=$1", revision))
}

func (s EpusdtSettings) binding() []byte {
	return fmt.Appendf(nil, "%d/%t/%s/%s", s.Revision, s.Enabled, s.GatewayURL, s.PID)
}

func (s EpusdtSettings) open(secret []byte) (string, error) {
	box, err := secretbox.New(secret, credentialPurpose("epusdt", false))
	if err != nil {
		return "", err
	}
	raw, err := box.Open(nil, nil, s.encrypted, s.binding())
	if err != nil {
		return "", err
	}
	defer clear(raw)
	return string(raw), nil
}

func (s EpusdtSettings) Client(secret []byte) (*epusdt.Client, error) {
	return s.ClientWithTransport(secret, nil)
}

func (s EpusdtSettings) ClientWithTransport(secret []byte, transport http.RoundTripper) (*epusdt.Client, error) {
	if !s.Enabled {
		return nil, ErrDisabled
	}
	key, err := s.open(secret)
	if err != nil {
		return nil, err
	}
	return s.newClient(key, transport)
}

func (s EpusdtSettings) newClient(key string, transport http.RoundTripper) (*epusdt.Client, error) {
	if transport == nil {
		transport = xui.Client{}.PublicTransport()
	}
	return epusdt.New(epusdt.Config{BaseURL: s.GatewayURL, PID: s.PID, SecretKey: key, Transport: transport})
}

// Keep both the previous and replacement secrets out of the audit log.
func epusdtKeyInReason(reason, key string) bool {
	const size = 8
	for i := 0; i+size <= len(reason); i++ {
		if strings.Contains(key, reason[i:i+size]) {
			return true
		}
	}
	return false
}

func (s *EpusdtSettings) seal(secret []byte, old EpusdtSettings, body contract.UpdateEpusdtSettings) error {
	if !s.Enabled && !old.HasSecret() && body.SecretKey == nil && body.GatewayURL == "" && body.PID == "" {
		return nil
	}
	origin, path, err := xui.NormalizeBase(body.GatewayURL)
	if err != nil || path != "" {
		return Invalid("请填写 EPUSDT 网关的公网 HTTPS 地址，不含路径、参数或凭据")
	}
	s.GatewayURL, s.PID = origin, strings.TrimSpace(body.PID)
	var previous string
	if old.HasSecret() {
		previous, err = old.open(secret)
		if err != nil {
			return err
		}
	}
	key := previous
	switch {
	case body.SecretKey != nil:
		key = *body.SecretKey
	case !old.HasSecret():
		return Invalid("首次配置请填写 EPUSDT 商户密钥")
	case s.GatewayURL != old.GatewayURL || s.PID != old.PID:
		return Invalid("更换网关或商户编号后请重新填写 EPUSDT 商户密钥")
	}
	if len(key) < 16 || key == "epusdt_secret_key" {
		return Invalid("请填写至少 16 位的 EPUSDT 商户密钥，勿使用公开示例密钥")
	}
	if _, err = s.newClient(key, nil); err != nil {
		return Invalid("请检查 EPUSDT 商户编号和商户密钥")
	}
	if stripeKeyPrefix.MatchString(body.Reason) || epusdtKeyInReason(body.Reason, previous) || epusdtKeyInReason(body.Reason, key) {
		return Invalid("操作原因中请勿填写密钥")
	}
	for _, k := range []string{previous, key} {
		if k != "" && (strings.Contains(s.PID, k) || strings.Contains(origin, strings.ToLower(k))) {
			return Invalid("网关地址和商户编号中请勿填写密钥")
		}
	}
	box, err := secretbox.New(secret, credentialPurpose("epusdt", false))
	if err != nil {
		return err
	}
	s.encrypted = box.Seal(nil, nil, []byte(key), s.binding())
	return nil
}

func SaveEpusdt(ctx context.Context, tx *sql.Tx, secret []byte, body contract.UpdateEpusdtSettings) (EpusdtSettings, error) {
	if body.Revision < 1 {
		return EpusdtSettings{}, Invalid("请提交有效的配置版本")
	}
	old, err := EpusdtLatest(ctx, tx)
	if err != nil {
		return EpusdtSettings{}, err
	}
	if body.Revision != old.Revision {
		return EpusdtSettings{}, ErrConflict
	}
	if _, err := paymentEnvironment(false, body.Enabled, new(false), body.ConfirmLive); err != nil {
		return EpusdtSettings{}, err
	}
	next := EpusdtSettings{Revision: old.Revision + 1, Enabled: body.Enabled}
	if err := next.seal(secret, old, body); err != nil {
		return EpusdtSettings{}, err
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO epusdt_settings(revision,enabled,gateway_url,pid,secret_key)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT (revision) DO NOTHING RETURNING revision`,
		next.Revision, next.Enabled, next.GatewayURL, next.PID, next.encrypted).Scan(&next.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return EpusdtSettings{}, ErrConflict
	}
	return next, err
}
