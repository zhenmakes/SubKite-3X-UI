// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"net/http/httptest"
	"testing"
)

func TestSupportAccessIsLimitedToTicketHandling(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		allowed      bool
	}{
		{"GET", "/api/admin/tickets", true},
		{"GET", "/api/admin/tickets/example", true},
		{"GET", "/api/admin/tickets/example/context", true},
		{"POST", "/api/admin/tickets/example/reply", true},
		{"POST", "/api/admin/tickets", false},
		{"POST", "/api/admin/tickets/example", false},
		{"POST", "/api/admin/tickets/example/context", false},
		{"GET", "/api/admin/tickets/example/reply", false},
		{"GET", "/api/admin/tickets/example/owner", false},
		{"GET", "/api/admin/tickets/example/context/secret", false},
		{"GET", "/api/admin/tickets/../settings", false},
		{"GET", "/api/admin/tickets//context", false},
		{"GET", "/api/admin/tickets-extra", false},
		{"GET", "/api/admin/orders", false},
		{"GET", "/api/admin/settings", false},
	} {
		if got := supportRoute(httptest.NewRequest(tc.method, tc.path, nil)); got != tc.allowed {
			t.Errorf("%s %s allowed=%v", tc.method, tc.path, got)
		}
	}
}
