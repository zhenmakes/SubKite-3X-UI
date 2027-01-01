// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package reminders

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/internal/store"
)

func TestReminderThresholds(t *testing.T) {
	const max = math.MaxInt64
	for _, tt := range []struct {
		base, quota, total int64
		want               string
	}{
		{0, 0, 0, ""}, {40, 140, 39, ""}, {40, 140, 119, ""},
		{40, 140, 120, "subscription.usage_80"}, {40, 140, 130, "subscription.usage_90"},
		{40, 140, 200, "subscription.exhausted"},
		{0, 11, 8, ""}, {0, 11, 9, "subscription.usage_80"}, {0, 11, 10, "subscription.usage_90"},
		{0, 1, 1, "subscription.exhausted"},
		{0, max, max - max/5 - 1, ""}, {0, max, max - max/5, "subscription.usage_80"},
		{0, max, max - max/10, "subscription.usage_90"}, {0, max, max, "subscription.exhausted"},
	} {
		s := store.Subscription{CycleBaseBytes: tt.base, QuotaBytes: tt.quota}
		require.Equal(t, tt.want, usageKind(s, tt.total), "%+v", tt)
	}
	now := time.Now()
	for _, tt := range []struct {
		left time.Duration
		want string
	}{
		{-time.Second, ""}, {0, ""}, {time.Second, "subscription.expiry_1"},
		{24 * time.Hour, "subscription.expiry_1"}, {24*time.Hour + time.Microsecond, "subscription.expiry_3"},
		{72 * time.Hour, "subscription.expiry_3"}, {72*time.Hour + time.Second, "subscription.expiry_7"},
		{168 * time.Hour, "subscription.expiry_7"}, {168*time.Hour + time.Microsecond, ""},
	} {
		require.Equal(t, tt.want, expiryKind(now.Add(tt.left), now), tt.left.String())
	}
}
