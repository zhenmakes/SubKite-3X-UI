// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"subkite.local/subscriptions/internal/auth"
)

// Keep generated operations and the actual chi registrations in lockstep.
// This also catches accidentally mounting the whole generated router.
func TestPortalRouteSets(t *testing.T) {
	data, err := os.ReadFile("../../api/openapi.yaml")
	require.NoError(t, err)
	var spec struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	require.NoError(t, yaml.Unmarshal(data, &spec))
	require.NotEmpty(t, spec.Paths)
	for name, h := range map[string]http.Handler{
		"user":  New(nil, auth.New(nil, false), nil, nil),
		"staff": NewAdmin(nil, auth.NewStaff(nil, false), nil, nil),
	} {
		want := map[string]bool{"GET /healthz": true}
		if name == "user" {
			want["GET /sub/{token}"] = true
			want["POST /api/payments/alipay/notify"] = true
			want["POST /api/payments/stripe/webhook"] = true
			want["POST /api/payments/epusdt/notify"] = true
		}
		for path, entry := range spec.Paths {
			scope := entry["x-portal"]
			require.Contains(t, []string{"staff", "user", "both"}, scope, path)
			if scope != name && scope != "both" {
				continue
			}
			for _, method := range []string{"get", "post", "put", "patch", "delete", "head", "options", "trace"} {
				if _, ok := entry[method]; ok {
					want[strings.ToUpper(method)+" "+path] = true
				}
			}
		}
		got := map[string]bool{}
		require.NoError(t, chi.Walk(h.(chi.Routes), func(method, path string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			got[method+" "+path] = true
			return nil
		}))
		require.Equal(t, want, got, name)
	}
}
