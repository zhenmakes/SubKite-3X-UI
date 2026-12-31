// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"errors"
	"io"
	"net/http"

	"github.com/zhenmakes/paykoi"

	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/payments"
)

// This endpoint runs only on the customer portal. Never decode and re-encode
// a Stripe notification before signature verification.
func (a *API) stripeWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil || r.URL.RawQuery != "" || len(r.Header.Values("Stripe-Signature")) != 1 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	err = a.orders.ReceiveStripe(r.Context(), paykoi.WebhookInput{Method: r.Method, RequestURI: r.RequestURI, Header: r.Header, Body: body})
	switch {
	case err == nil:
		w.WriteHeader(http.StatusOK)
	case errors.Is(err, commerce.ErrSignature), errors.Is(err, commerce.ErrInvalid), errors.Is(err, payments.ErrDisabled):
		w.WriteHeader(http.StatusBadRequest)
	default:
		// Ask Stripe to redeliver after a transient lookup or database failure.
		w.WriteHeader(http.StatusServiceUnavailable)
	}
}
