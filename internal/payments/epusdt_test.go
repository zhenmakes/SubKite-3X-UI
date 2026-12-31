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
	"subkite.local/subscriptions/internal/testdb"
)

func TestEpusdtValidation(t *testing.T) {
	secret := make([]byte, 32)
	rand.Read(secret)
	key := rand.Text()
	body := contract.UpdateEpusdtSettings{
		GatewayURL: "https://pay.example.test", PID: "merchant_1", SecretKey: &key, Reason: "配置商户",
	}
	seal := func(body contract.UpdateEpusdtSettings) error {
		next := EpusdtSettings{Revision: 2, Enabled: true}
		return next.seal(secret, EpusdtSettings{Revision: 1}, body)
	}
	for _, raw := range []string{
		"", "http://pay.example.test", "https://localhost", "https://127.0.0.1", "https://10.0.0.1", "https://[::1]",
		"https://u:p@pay.example.test", "https://pay.example.test/path", "https://pay.example.test?x=1",
		"https://pay.example.test#", "https://pay.example.test:0", "https://" + key + ".example.test",
	} {
		bad := body
		bad.GatewayURL = raw
		require.ErrorAs(t, seal(bad), new(Invalid))
	}
	for _, pid := range []string{"", "invalid+pid", strings.Repeat("x", 129), key} {
		bad := body
		bad.PID = pid
		require.ErrorAs(t, seal(bad), new(Invalid))
	}
	for _, k := range []*string{
		nil, new(""), new(key[:15]), new("epusdt_secret_key"), new(key + " "), new("中" + key), new(strings.Repeat("x", 513)),
	} {
		bad := body
		bad.SecretKey = k
		require.ErrorAs(t, seal(bad), new(Invalid))
	}
	for _, length := range []int{16, 512} {
		good := body
		good.SecretKey = new(strings.Repeat("x", length))
		require.NoError(t, seal(good))
	}
}

func TestEpusdtSettings(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		secret, err := pool.AppSecret(ctx)
		require.NoError(t, err)
		save := func(body contract.UpdateEpusdtSettings) error {
			return pool.InTx(ctx, func(tx *sql.Tx) error {
				_, err := SaveEpusdt(ctx, tx, secret, body)
				return err
			})
		}
		initial, err := EpusdtLatest(ctx, pool)
		require.NoError(t, err)
		require.Equal(t, EpusdtSettings{Revision: 1}, initial)
		_, err = initial.Client(secret)
		require.ErrorIs(t, err, ErrDisabled)
		key := rand.Text()
		first := contract.UpdateEpusdtSettings{
			Revision: 1, Enabled: true, GatewayURL: "https://PAY.example.test:443/", PID: "merchant_1",
			SecretKey: &key, ConfirmLive: new(true), Reason: "启用渠道",
		}
		for _, confirm := range []*bool{nil, new(false)} {
			bad := first
			bad.ConfirmLive = confirm
			require.ErrorAs(t, save(bad), new(Invalid))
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
		original, err := EpusdtLatest(ctx, pool)
		require.NoError(t, err)
		require.Equal(t, 2, original.Revision)
		require.Equal(t, "https://pay.example.test", original.GatewayURL)
		require.True(t, original.Enabled && original.HasSecret())
		require.False(t, bytes.Contains(original.encrypted, []byte(key)))
		for _, tamper := range []func(*EpusdtSettings){
			func(s *EpusdtSettings) { s.Revision++ },
			func(s *EpusdtSettings) { s.Enabled = false },
			func(s *EpusdtSettings) { s.GatewayURL = "https://other.example.test" },
			func(s *EpusdtSettings) { s.PID = "merchant_2" },
		} {
			altered := original
			tamper(&altered)
			_, err = altered.open(secret)
			require.Error(t, err)
		}
		disable := contract.UpdateEpusdtSettings{
			Revision: 2, GatewayURL: original.GatewayURL, PID: first.PID, Reason: "暂时停用",
		}
		require.NoError(t, save(disable))
		stopped, err := EpusdtLatest(ctx, pool)
		require.NoError(t, err)
		_, err = stopped.Client(secret)
		require.ErrorIs(t, err, ErrDisabled)
		retained, err := stopped.open(secret)
		require.NoError(t, err)
		require.True(t, retained == key)
		require.NotEqual(t, original.encrypted, stopped.encrypted)

		change := first
		change.Revision, change.SecretKey = 3, nil
		change.GatewayURL = "https://other.example.test"
		require.ErrorAs(t, save(change), new(Invalid))
		change.GatewayURL, change.PID = first.GatewayURL, "merchant_2"
		require.ErrorAs(t, save(change), new(Invalid))
		replacement := rand.Text()
		change.SecretKey = &replacement
		for _, fragment := range []string{key[8:16], replacement[8:16]} {
			bad := change
			bad.Reason = "替换 " + fragment
			require.ErrorAs(t, save(bad), new(Invalid))
		}
		require.NoError(t, save(change))
		latest, err := EpusdtLatest(ctx, pool)
		require.NoError(t, err)
		newKey, err := latest.open(secret)
		require.NoError(t, err)
		require.True(t, newKey == replacement)
		archived, err := EpusdtByRevision(ctx, pool, 2)
		require.NoError(t, err)
		require.Equal(t, original, archived)
		_, err = archived.Client(secret)
		require.NoError(t, err)
		_, err = EpusdtByRevision(ctx, pool, 999)
		require.ErrorIs(t, err, sql.ErrNoRows)
	})
}
