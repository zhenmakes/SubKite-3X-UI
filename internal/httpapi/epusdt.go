// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"database/sql"
	"errors"
	"io"
	"net/http"

	"github.com/zhenmakes/paykoi"
	"subkite.local/subscriptions/internal/commerce"
)

// Only a committed receipt can be acknowledged. Transient failures (including
// callbacks that race the create response) must still be retried by GMPay.
func (a *API) epusdtNotify(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil || r.URL.RawQuery != "" || len(r.Header.Values("Content-Type")) != 1 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	ack, err := a.orders.ReceiveEpusdt(r.Context(), paykoi.WebhookInput{Method: r.Method, RequestURI: r.RequestURI, Header: r.Header, Body: body})
	switch {
	case err == nil:
		w.Header().Set("Content-Type", ack.ContentType)
		w.WriteHeader(ack.StatusCode)
		_, _ = w.Write(ack.Body)
	case errors.Is(err, commerce.ErrSignature), errors.Is(err, commerce.ErrInvalid), errors.Is(err, sql.ErrNoRows):
		w.WriteHeader(http.StatusBadRequest)
	default:
		w.WriteHeader(http.StatusServiceUnavailable)
	}
}
