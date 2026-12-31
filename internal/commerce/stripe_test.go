// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package commerce

import (
	"crypto/rand"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/payments"
	"subkite.local/subscriptions/internal/testdb"
)

type checkoutTransport func(*http.Request) (*http.Response, error)

func (fn checkoutTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestStripeDisabledDuringCheckout(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		s, owner, oldOrder := setupStripeWindow(t, pool)
		o, err := s.Create(ctx, Purchase{Owner: owner, Kind: "purchase", Plan: "duo", Request: rand.Text()})
		require.NoError(t, err)
		original := http.DefaultTransport
		t.Cleanup(func() { http.DefaultTransport = original })
		session := "cs_test_" + rand.Text()
		http.DefaultTransport = checkoutTransport(func(r *http.Request) (*http.Response, error) {
			defer r.Body.Close()
			require.Equal(t, http.MethodPost, r.Method)
			require.NoError(t, pool.InTx(ctx, func(tx *sql.Tx) error {
				_, err := payments.SaveStripe(ctx, tx, s.key, contract.UpdateStripeSettings{
					Enabled: false, Revision: 2, Reason: "等待响应时停用测试收银台",
				})
				return err
			}))
			body := fmt.Sprintf(`{"object":"checkout.session","id":%q,"livemode":false,"mode":"payment",
                "client_reference_id":%q,"currency":"cny","amount_total":%d,"expires_at":%d,
                "url":"https://checkout.stripe.com/c/pay/%s","status":"open","payment_status":"unpaid"}`,
				session, o.ID, o.AmountMinor, o.PayBefore.Time.Unix(), session)
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)),
				Header: http.Header{"Content-Type": {"application/json"}}}, nil
		})
		// Enabling Stripe must not extend or reserve an older order.
		_, err = s.CheckoutWithMethod(ctx, oldOrder, owner, "stripe")
		require.ErrorIs(t, err, ErrStripeWindow)
		_, err = readStripeAttempt(ctx, pool, oldOrder)
		require.ErrorIs(t, err, sql.ErrNoRows)

		// A late creation response still needs a binding for reconciliation,
		// but the disabled channel must not redirect the buyer.
		result, err := s.CheckoutWithMethod(ctx, o.ID, owner, "stripe")
		require.ErrorIs(t, err, payments.ErrDisabled)
		require.Empty(t, result.URL)
		a, err := readStripeAttempt(ctx, pool, o.ID)
		require.NoError(t, err)
		require.Equal(t, session, a.session)
		require.Equal(t, 2, a.revision)
	})
}

func setupStripeWindow(t *testing.T, pool *db.DB) (*Service, string, string) {
	t.Helper()
	s, _, o := reviewFixture(t, pool)
	s.SetPaymentOrigin(checkoutOrigin)
	require.Equal(t, 15*time.Minute, o.PayBefore.Time.Sub(o.CreatedAt.Time))
	require.NoError(t, pool.InTx(t.Context(), func(tx *sql.Tx) error {
		_, err := payments.SaveStripe(t.Context(), tx, s.key, contract.UpdateStripeSettings{
			Enabled: true, Revision: 1, APIKey: new("rk_test_" + rand.Text()), Reason: "启用测试收银台",
		})
		return err
	}))
	return s, o.OwnerID, o.ID
}
