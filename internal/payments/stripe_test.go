// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package payments

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/secretbox"
	"subkite.local/subscriptions/internal/testdb"
)

func TestStripeCredentialValidation(t *testing.T) {
	secret := make([]byte, 32)
	rand.Read(secret)
	key, webhook := "rk_test_"+rand.Text(), "whsec_"+rand.Text()
	first := contract.UpdateStripeSettings{Enabled: true, APIKey: &key, WebhookSecret: &webhook}
	seal := func(body contract.UpdateStripeSettings) error {
		next := StripeSettings{Revision: 2, Enabled: body.Enabled, Sandbox: true}
		return next.seal(secret, StripeSettings{Revision: 1, Sandbox: true}, body)
	}
	for _, bad := range []string{
		"", "sk_live_" + rand.Text(), "rk_live_" + rand.Text(), "pk_test_" + rand.Text(), "rk_test_" + rand.Text()[:11],
		" " + key, key + " ", key + "\n", key + "/suffix", key + "汉字", "rk_test_" + strings.Repeat("a", 505),
	} {
		body := first
		body.APIKey = &bad
		require.ErrorAs(t, seal(body), new(Invalid))
	}
	for _, bad := range []string{key, " ", webhook + " ", webhook + "?", "whsec_" + rand.Text()[:11], "whsec_" + strings.Repeat("a", 507)} {
		body := first
		body.WebhookSecret = &bad
		require.ErrorAs(t, seal(body), new(Invalid))
	}
	for _, reason := range []string{key, webhook, "替换 " + key[10:22], "签名 " + webhook[12:20], "旧密钥 SK_LIVE_" + rand.Text()} {
		body := first
		body.Reason = reason
		require.ErrorAs(t, seal(body), new(Invalid))
	}
	require.ErrorAs(t, seal(contract.UpdateStripeSettings{Enabled: true}), new(Invalid))
	require.ErrorAs(t, seal(contract.UpdateStripeSettings{WebhookSecret: &webhook}), new(Invalid))
	require.NoError(t, seal(contract.UpdateStripeSettings{}))
	require.NoError(t, seal(contract.UpdateStripeSettings{
		Enabled: true, APIKey: new("sk_test_" + rand.Text()[:12]), WebhookSecret: new("whsec_" + rand.Text()[:12]),
	}))
	require.NoError(t, seal(contract.UpdateStripeSettings{
		Enabled: true, APIKey: new("rk_test_" + strings.Repeat("a", 504)), WebhookSecret: new("whsec_" + strings.Repeat("a", 506)),
	}))
}

func TestStripeSettings(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		secret := make([]byte, 32)
		rand.Read(secret)
		key, endpoint := "rk_test_"+rand.Text(), "whsec_"+rand.Text()
		save := func(body contract.UpdateStripeSettings) error {
			return pool.InTx(ctx, func(tx *sql.Tx) error {
				_, err := SaveStripe(ctx, tx, secret, body)
				return err
			})
		}
		check := func(revision int, enabled bool, api, webhook string) StripeSettings {
			t.Helper()
			s, err := StripeLatest(ctx, pool)
			require.NoError(t, err)
			require.Equal(t, revision, s.Revision)
			require.Equal(t, enabled, s.Enabled)
			require.Equal(t, api != "", s.HasKey())
			require.Equal(t, webhook != "", s.HasWebhookSecret)
			active, err := StripeEnabled(ctx, pool, false)
			require.NoError(t, err)
			require.Equal(t, enabled, active)
			if s.HasKey() {
				k, err := s.open(secret)
				require.NoError(t, err)
				require.True(t, k.APIKey == api && k.WebhookSecret == webhook)
				require.False(t, bytes.Contains(s.encrypted, []byte(api)))
				require.False(t, bytes.Contains(s.encrypted, []byte(endpoint)))
			}
			rev, client, err := StripeCurrent(ctx, pool, secret)
			require.Equal(t, revision, rev)
			if enabled {
				require.NoError(t, err)
				require.NotNil(t, client)
			} else {
				require.ErrorIs(t, err, ErrDisabled)
				require.Nil(t, client)
			}
			return s
		}
		check(1, false, "", "")
		require.ErrorAs(t, save(contract.UpdateStripeSettings{}), new(Invalid))
		first := contract.UpdateStripeSettings{
			Revision: 1, Enabled: true, APIKey: &key, WebhookSecret: &endpoint, Reason: "启用测试环境",
		}
		results := make(chan error, 2)
		for range 2 {
			go func() { results <- save(first) }()
		}
		one, two := <-results, <-results
		if one != nil {
			one, two = two, one
		}
		require.NoError(t, one)
		require.ErrorIs(t, two, ErrConflict)
		original := check(2, true, key, endpoint)
		legacy, err := secretbox.New(secret, "stripe-sandbox")
		require.NoError(t, err)
		_, err = legacy.Open(nil, nil, original.encrypted, []byte("2/true/true"))
		require.NoError(t, err)
		_, err = original.open(make([]byte, 32))
		require.Error(t, err)
		for _, tamper := range []func(*StripeSettings){
			func(s *StripeSettings) { s.Revision++ },
			func(s *StripeSettings) { s.Enabled = false },
			func(s *StripeSettings) { s.HasWebhookSecret = false },
		} {
			s := original
			tamper(&s)
			_, err = s.open(secret)
			require.Error(t, err)
		}

		// Omission retains both credentials. Disabling leaves old attempts usable.
		require.NoError(t, save(contract.UpdateStripeSettings{Revision: 2, Reason: "暂时停用"}))
		disabled := check(3, false, key, endpoint)
		require.False(t, bytes.Equal(disabled.encrypted, original.encrypted))
		_, err = StripeByRevision(ctx, pool, secret, 2)
		require.NoError(t, err)
		_, err = StripeByRevision(ctx, pool, secret, 3)
		require.ErrorIs(t, err, ErrDisabled)
		_, err = StripeByRevision(ctx, pool, secret, 999)
		require.ErrorIs(t, err, sql.ErrNoRows)

		nextKey, nextEndpoint := "sk_test_"+rand.Text(), "whsec_"+rand.Text()
		change := contract.UpdateStripeSettings{Revision: 3, Enabled: true, APIKey: &nextKey, Reason: "切换测试账户"}
		require.ErrorAs(t, save(change), new(Invalid))
		change.WebhookSecret = &nextEndpoint
		for _, fragment := range []string{key[11:23], endpoint[10:21], nextKey[13:23], nextEndpoint[14:24]} {
			bad := change
			bad.Reason = "更换 " + fragment
			require.ErrorAs(t, save(bad), new(Invalid))
		}
		require.NoError(t, save(change))
		check(4, true, nextKey, nextEndpoint)
		require.NoError(t, save(contract.UpdateStripeSettings{
			Revision: 4, Enabled: true, APIKey: &key, WebhookSecret: new(""), Reason: "切换账户并移除回调",
		}))
		check(5, true, key, "")
		// Neither disabling nor deleting the current webhook secret may
		// overwrite the verifier for an existing payment attempt.
		archived, err := readStripe(pool.QueryRowContext(ctx, selectStripeSettings+" WHERE revision=$1", 2))
		require.NoError(t, err)
		saved, err := archived.open(secret)
		require.NoError(t, err)
		require.True(t, saved.APIKey == key && saved.WebhookSecret == endpoint)
		client, err := StripeByRevision(ctx, pool, secret, 2)
		require.NoError(t, err)
		require.NotNil(t, client)

		liveKey, liveEndpoint := "rk_live_"+rand.Text(), "whsec_"+rand.Text()
		live := contract.UpdateStripeSettings{
			Revision: 5, Enabled: true, Sandbox: new(false), ConfirmLive: new(true),
			APIKey: &liveKey, WebhookSecret: &liveEndpoint,
		}
		for _, bad := range []func(*contract.UpdateStripeSettings){
			func(v *contract.UpdateStripeSettings) { v.APIKey = nil },
			func(v *contract.UpdateStripeSettings) { v.APIKey = &key },
			func(v *contract.UpdateStripeSettings) { v.APIKey = new("pk_live_" + rand.Text()) },
			func(v *contract.UpdateStripeSettings) { v.WebhookSecret = nil },
			func(v *contract.UpdateStripeSettings) { v.ConfirmLive = nil },
			func(v *contract.UpdateStripeSettings) { v.ConfirmLive = new(false) },
			func(v *contract.UpdateStripeSettings) { v.Reason = "替换 " + key[11:23] },
		} {
			v := live
			bad(&v)
			require.ErrorAs(t, save(v), new(Invalid))
		}
		require.NoError(t, save(live))
		current := check(6, true, liveKey, liveEndpoint)
		require.False(t, current.Sandbox)
		tampered := current
		tampered.Sandbox = true
		_, err = tampered.open(secret)
		require.Error(t, err)
		back := contract.UpdateStripeSettings{Revision: 6, Enabled: true}
		require.ErrorAs(t, save(back), new(Invalid))
		back.Sandbox = new(true)
		require.NoError(t, save(back))
		require.True(t, check(7, true, key, "").Sandbox)
		_, err = StripeByRevision(ctx, pool, secret, 6)
		require.NoError(t, err)
		live.Revision, live.APIKey, live.WebhookSecret = 7, nil, nil
		require.NoError(t, save(live))
		require.False(t, check(8, true, liveKey, liveEndpoint).Sandbox)
	})
}
