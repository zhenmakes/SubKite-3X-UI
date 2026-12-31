// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package payments

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/zhenmakes/paykoi"
	"github.com/zhenmakes/paykoi/alipay"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/secretbox"
	"subkite.local/subscriptions/internal/testdb"
)

func TestAlipaySettings(t *testing.T) {
	keyPair := func() (string, string) {
		t.Helper()
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		require.NoError(t, err)
		return base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PrivateKey(k)),
			base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PublicKey(&k.PublicKey))
	}
	privateA, publicA := keyPair()
	privateB, publicB := keyPair()
	secret := make([]byte, 32)
	rand.Read(secret)
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		save := func(body contract.UpdateAlipaySettings) error {
			return pool.InTx(ctx, func(tx *sql.Tx) error {
				_, err := Save(ctx, tx, secret, body)
				return err
			})
		}
		checkApp := func(client *alipay.Client, id string) {
			t.Helper()
			out, err := client.Create(ctx, paykoi.CreateRequest{
				OrderID: "test", Subject: "测试", Amount: paykoi.Amount{Minor: 1, Currency: paykoi.CNY},
			})
			require.NoError(t, err)
			u, err := url.Parse(out.RedirectURL)
			require.NoError(t, err)
			require.Equal(t, id, u.Query().Get("app_id"))
		}

		enabled, err := Enabled(ctx, pool)
		require.NoError(t, err)
		require.False(t, enabled)
		_, _, err = Current(ctx, pool, secret)
		require.ErrorIs(t, err, ErrDisabled)

		first := contract.UpdateAlipaySettings{Revision: 1, Enabled: true, AppID: "123", SellerID: "45",
			PrivateKey: &privateA, AlipayPublicKey: &publicB, Reason: "测试支付"}
		for _, bad := range []func(*contract.UpdateAlipaySettings){
			func(v *contract.UpdateAlipaySettings) { v.PrivateKey = nil },
			func(v *contract.UpdateAlipaySettings) { v.AlipayPublicKey = new(" ") },
			func(v *contract.UpdateAlipaySettings) { v.PrivateKey, v.AlipayPublicKey = nil, nil },
			func(v *contract.UpdateAlipaySettings) { v.AppID = "bad" },
			func(v *contract.UpdateAlipaySettings) { v.SellerID = "" },
			func(v *contract.UpdateAlipaySettings) { v.AlipayPublicKey = &publicA },
			func(v *contract.UpdateAlipaySettings) { v.Reason = "密钥：" + privateA[96:160] },
		} {
			body := first
			bad(&body)
			require.ErrorAs(t, save(body), new(Invalid))
		}
		// Competing edits may only create one revision.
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

		s, err := Latest(ctx, pool)
		require.NoError(t, err)
		require.Equal(t, 2, s.Revision)
		require.True(t, s.HasKeys())
		require.False(t, bytes.Contains(s.encrypted, []byte(privateA)))
		require.False(t, bytes.Contains(s.encrypted, []byte(publicB)))
		// Existing deployments must keep using the original key derivation
		// and associated data for their pre-switch sandbox credentials.
		legacy, err := secretbox.New(secret, "alipay-sandbox")
		require.NoError(t, err)
		_, err = legacy.Open(nil, nil, s.encrypted, []byte("2/true/123/45"))
		require.NoError(t, err)
		_, err = s.open(make([]byte, 32))
		require.Error(t, err)
		changed := s
		changed.AppID = "789"
		_, err = changed.open(secret)
		require.Error(t, err)
		changed = s
		changed.Revision++
		_, err = changed.open(secret)
		require.Error(t, err)

		update := contract.UpdateAlipaySettings{Revision: 2, AppID: "789", SellerID: "45", Enabled: true}
		require.ErrorAs(t, save(update), new(Invalid))
		update.PrivateKey, update.AlipayPublicKey = &privateB, &publicA
		require.NoError(t, save(update))
		rev, client, err := Current(ctx, pool, secret)
		require.NoError(t, err)
		require.Equal(t, 3, rev)
		checkApp(client, "789")

		update.Revision, update.Enabled = 3, false
		update.PrivateKey, update.AlipayPublicKey = nil, new("")
		require.NoError(t, save(update))
		_, _, err = Current(ctx, pool, secret)
		require.ErrorIs(t, err, ErrDisabled)
		client, err = ByRevision(ctx, pool, secret, 2)
		require.NoError(t, err)
		checkApp(client, "123")
		client, err = ByRevision(ctx, pool, secret, 3)
		require.NoError(t, err)
		checkApp(client, "789")

		update.Revision, update.Enabled = 4, true
		require.NoError(t, save(update))
		rev, client, err = Current(ctx, pool, secret)
		require.NoError(t, err)
		require.Equal(t, 5, rev)
		checkApp(client, "789")

		// Even if a merchant uses the same identifiers for both environments,
		// the first live revision must supply its own keys and confirmation.
		live := contract.UpdateAlipaySettings{
			Revision: 5, AppID: "789", SellerID: "45", Enabled: true, Sandbox: new(false), ConfirmLive: new(true),
		}
		require.ErrorAs(t, save(live), new(Invalid))
		live.AppID, live.PrivateKey, live.AlipayPublicKey = "901", &privateA, &publicB
		badReason := live
		badReason.Reason = "替换 " + privateB[96:160]
		require.ErrorAs(t, save(badReason), new(Invalid))
		missing := live
		missing.ConfirmLive = nil
		require.ErrorAs(t, save(missing), new(Invalid))
		require.NoError(t, save(live))
		current, err := Latest(ctx, pool)
		require.NoError(t, err)
		require.False(t, current.Sandbox)
		tampered := current
		tampered.Sandbox = true
		_, err = tampered.open(secret)
		require.Error(t, err)
		other, err := current.Alternate(ctx, pool)
		require.NoError(t, err)
		require.True(t, other.Sandbox)
		require.Equal(t, "789", other.AppID)
		update.Revision = 6
		require.ErrorAs(t, save(update), new(Invalid))
		update.Sandbox = new(true)
		require.NoError(t, save(update))
		live.Revision, live.PrivateKey, live.AlipayPublicKey = 7, nil, nil
		require.NoError(t, save(live))
		for version, gateway := range map[int]string{5: alipay.SandboxGateway, 6: alipay.ProductionGateway, 7: alipay.SandboxGateway, 8: alipay.ProductionGateway} {
			client, err := ByRevision(ctx, pool, secret, version)
			require.NoError(t, err)
			out, err := client.Create(ctx, paykoi.CreateRequest{
				OrderID: "test", Subject: "测试", Amount: paykoi.Amount{Minor: 1, Currency: paykoi.CNY},
			})
			require.NoError(t, err)
			u, err := url.Parse(out.RedirectURL)
			require.NoError(t, err)
			require.Equal(t, gateway, u.Scheme+"://"+u.Host+u.Path)
		}
	})
}
