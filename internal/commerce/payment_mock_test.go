// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"

	"subkite.local/subscriptions/internal/store"
)

// This fake gateway is only linked into the test binary. Exercise the real
// accounting path, including exact-body authentication and duplicate events.
type mockChannel []byte

type DemoReceipt struct {
	Merchant, Transaction, Order, Status, Amount, Currency string
}

func sign(key, raw []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(raw)
	return mac.Sum(nil)
}

func signedHeader(signature string) http.Header {
	return http.Header{"X-Test-Signature": {signature}}
}

func (m mockChannel) Verify(_ context.Context, raw []byte, header http.Header) (Receipt, error) {
	sig, err := hex.DecodeString(header.Get("X-Test-Signature"))
	if len(m) < 32 || err != nil || !hmac.Equal(sign(m, raw), sig) {
		return Receipt{}, ErrSignature
	}
	var event DemoReceipt
	if json.Unmarshal(raw, &event) != nil || event.Merchant != "subkite-demo" || event.Status != "paid" {
		return Receipt{}, ErrInvalid
	}
	amount, err := strconv.ParseInt(event.Amount, 10, 64)
	if err != nil {
		return Receipt{}, ErrInvalid
	}
	return Receipt{Transaction: event.Transaction, Order: event.Order, Amount: amount, Currency: event.Currency}, nil
}

func (s *Service) payForTest(ctx context.Context, id, owner string) (store.Order, error) {
	o, err := store.New(s.pool).OwnedOrder(ctx, store.OwnedOrderParams{ID: id, OwnerID: owner})
	if err != nil {
		return o, err
	}
	raw, err := json.Marshal(DemoReceipt{"subkite-demo", "demo-" + o.ID, o.ID, "paid", strconv.FormatInt(o.AmountMinor, 10), o.Currency})
	if err != nil {
		return o, err
	}
	return s.Receive(ctx, mockChannel(s.key), raw, signedHeader(hex.EncodeToString(sign(s.key, raw))))
}
