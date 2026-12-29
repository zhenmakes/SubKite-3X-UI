// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/adapters/demopanel"
	"subkite.local/subscriptions/internal/auth"
	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/httpapi"
	"subkite.local/subscriptions/internal/testdb"
)

type usageFixture struct {
	admin, owner *browser
	creds        contract.Credentials
	sub          contract.Subscription
	path         string
}

func setupUsage(t *testing.T, pool *db.DB) usageFixture {
	t.Helper()
	key, err := pool.AppSecret(t.Context())
	require.NoError(t, err)
	orders, err := commerce.New(pool, demopanel.Panel{Pool: pool}, key, true)
	require.NoError(t, err)
	startWorker(t, orders)
	server := httptest.NewServer(httpapi.New(pool, auth.New(pool, false), orders, key))
	t.Cleanup(server.Close)
	admin, owner := newBrowser(t, server.URL), newBrowser(t, server.URL)
	admin.request(t, "POST", "/api/setup", contract.SetupRequest{
		Email: "operator@example.test", Password: rand.Text(),
	}, 200)
	creds := register(t, owner)
	pending := fetch[contract.Order](t, owner, "POST", "/api/orders", contract.Purchase{
		PlanID: "duo", Kind: "purchase", RequestID: rand.Text(),
	})
	payAndWait(t, owner, pending)
	sub := onlySubscription(t, owner)
	readyLines(t, sub.Lines)
	return usageFixture{admin, owner, creds, sub, "/api/admin/subscriptions/" + sub.ID + "/usage"}
}

func usageSample(sub contract.Subscription, observed time.Time, first, second string) map[string]any {
	return map[string]any{
		"version": sub.Version, "observedAt": observed.UTC().Format(time.RFC3339Nano),
		"requestId": rand.Text(), "reason": "sample-" + rand.Text(),
		"counters": []contract.UsageCounter{
			{Code: sub.Lines[0].Code, Bytes: first}, {Code: sub.Lines[1].Code, Bytes: second},
		},
	}
}

func TestUsageAccessAndValidation(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupUsage(t, pool)
		now := time.Now().UTC().Truncate(time.Second)
		valid := usageSample(f.sub, now, "0", "12")
		guest := newBrowser(t, f.admin.origin)
		guest.request(t, "POST", f.path, valid, 401)
		f.owner.request(t, "POST", f.path, valid, 403)
		other := newBrowser(t, f.admin.origin)
		creds := register(t, other)
		id := fetch[contract.User](t, other, "GET", "/api/me", nil).ID
		other.request(t, "POST", f.path, valid, 403)
		f.admin.request(t, "POST", "/api/admin/users/"+id+"/support", supportChange(true, 1, "客服轮值"), 200)
		agent := supportLogin(t, f.admin.origin, creds, id, "support")
		agent.request(t, "POST", f.path, valid, 403)
		agent.request(t, "GET", "/api/admin/subscriptions", nil, 403)
		f.admin.request(t, "POST", "/api/admin/subscriptions/"+uuid.NewString()+"/usage", valid, 404)
		for _, field := range []string{"version", "observedAt", "requestId", "counters", "reason"} {
			input := usageSample(f.sub, now, "0", "12")
			delete(input, field)
			f.admin.request(t, "POST", f.path, input, 400)
		}
		first, second := f.sub.Lines[0].Code, f.sub.Lines[1].Code
		for _, tc := range []struct {
			key   string
			value any
		}{
			{"version", 0}, {"reason", " "}, {"requestId", " "}, {"requestId", "line\nbreak"},
			{"observedAt", "not-a-time"}, {"observedAt", now.Add(time.Hour).Format(time.RFC3339)},
			{"observedAt", now.Format("2006-01-02T15:04:05")},
			{"counters", nil}, {"counters", []contract.UsageCounter{}},
			{"counters", []contract.UsageCounter{{Code: second, Bytes: "1"}}},
			{"counters", []contract.UsageCounter{{Code: first, Bytes: "1"}, {Code: first, Bytes: "2"}}},
			{"counters", []contract.UsageCounter{{Code: first, Bytes: "1"}, {Code: "OTHER", Bytes: "2"}}},
			{"counters", []map[string]any{{"code": first, "bytes": 1}, {"code": second, "bytes": "2"}}},
		} {
			input := usageSample(f.sub, now, "0", "12")
			input[tc.key] = tc.value
			f.admin.request(t, "POST", f.path, input, 400)
		}
		for _, invalid := range []string{"", "00", "01", "-1", "+1", " 1", "1.0", "1e3", "9223372036854775808"} {
			f.admin.request(t, "POST", f.path, usageSample(f.sub, now, invalid, "12"), 400)
		}
		f.admin.request(t, "POST", f.path, usageSample(f.sub, now, "9223372036854775807", "1"), 400)
		wrong := usageSample(f.sub, now, "0", "12")
		wrong["version"] = f.sub.Version + 1
		stale := f.admin.request(t, "POST", f.path, wrong, 409)
		require.Equal(t, "usage_conflict", ticketResponse[contract.Error](t, stale).Code)
		require.Equal(t, f.sub, onlySubscription(t, f.owner))
		require.Equal(t, "0", f.sub.UsedBytes)
		require.Empty(t, f.sub.UsageAt)
		require.Empty(t, f.sub.UsageCheckedAt)
		require.False(t, f.sub.UsageStale)
		require.False(t, f.sub.UsageReview)
		require.Equal(t, []contract.UsageCounter{}, f.sub.UsageCounters)
		var list []map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(f.owner.request(t, "GET", "/api/subscriptions", nil, 200), &list))
		require.Len(t, list, 1)
		for _, field := range []string{"usageAt", "usageCheckedAt", "usageStale", "usageReview", "usageCounters"} {
			require.True(t, list[0][field] != nil && string(list[0][field]) != "null", "missing %s", field)
		}
		accepted := fetch[contract.Subscription](t, f.admin, "POST", f.path, valid)
		require.Equal(t, "12", accepted.UsedBytes)
		require.Equal(t, accepted, onlySubscription(t, f.owner))
		require.Empty(t, fetch[[]contract.Subscription](t, agent, "GET", "/api/subscriptions", nil))
		base := "/api/admin/subscriptions/" + f.sub.ID
		reason := contract.Reason{Reason: "暂停期间检查"}
		paused := fetch[contract.Subscription](t, f.admin, "POST", base+"/pause", reason)
		require.Equal(t, accepted.UsageCounters, paused.UsageCounters)
		f.admin.request(t, "POST", f.path, usageSample(f.sub, now.Add(time.Second), "1", "12"), 409)
		require.Equal(t, paused, onlySubscription(t, f.owner))
		resumed := fetch[contract.Subscription](t, f.admin, "POST", base+"/resume", reason)
		require.Equal(t, accepted.UsageAt, resumed.UsageAt)
		require.Equal(t, accepted.UsageCounters, resumed.UsageCounters)
	})
}

func TestUsageRegressionAndRecovery(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupUsage(t, pool)
		now := time.Now().UTC().Truncate(time.Second)
		submit := func(input map[string]any) contract.Subscription {
			t.Helper()
			hidden := []string{input["requestId"].(string), input["reason"].(string), f.creds.Email, f.creds.Password}
			got := ticketResponse[contract.Subscription](t, f.admin.request(t, "POST", f.path, input, 200), hidden...)
			for _, tc := range []struct {
				b    *browser
				path string
			}{{f.owner, "/api/subscriptions"}, {f.admin, "/api/admin/subscriptions"}} {
				list := ticketResponse[[]contract.Subscription](t, tc.b.request(t, "GET", tc.path, nil, 200), hidden...)
				require.Equal(t, []contract.Subscription{got}, list)
			}
			return got
		}
		checkUnread(t, f.owner, 2)
		initial := usageSample(f.sub, now.Add(-25*time.Hour), "100", "200")
		trusted := submit(initial)
		require.Equal(t, "300", trusted.UsedBytes)
		require.Equal(t, initial["observedAt"], trusted.UsageAt)
		require.Equal(t, trusted.UsageAt, trusted.UsageCheckedAt)
		require.True(t, trusted.UsageStale)
		require.False(t, trusted.UsageReview)
		require.Equal(t, initial["counters"], trusted.UsageCounters)
		// A reordered retry still identifies counters by code.
		initial["counters"] = []contract.UsageCounter{trusted.UsageCounters[1], trusted.UsageCounters[0]}
		require.Equal(t, trusted, submit(initial))

		// A single regression invalidates the whole batch, even if the
		// combined total increased. Only the check time advances.
		regression := usageSample(f.sub, now.Add(-time.Minute), "99", "800")
		review := submit(regression)
		require.True(t, review.UsageReview)
		require.True(t, review.UsageStale)
		require.Equal(t, regression["observedAt"], review.UsageCheckedAt)
		require.Equal(t, trusted.UsageAt, review.UsageAt)
		require.Equal(t, trusted.UsedBytes, review.UsedBytes)
		require.Equal(t, trusted.UsageCounters, review.UsageCounters)
		require.Equal(t, review, submit(regression))
		require.Equal(t, review, submit(initial))
		for _, offset := range []time.Duration{-time.Minute, -2 * time.Minute} {
			f.admin.request(t, "POST", f.path, usageSample(f.sub, now.Add(offset), "120", "220"), 409)
		}
		require.Equal(t, review, onlySubscription(t, f.owner))
		// Use the last trusted counters, not the declined sample or the
		// highest individual value previously seen on each line.
		next := usageSample(f.sub, now, "120", "220")
		conflict := usageSample(f.sub, now, "120", "220")
		conflict["requestId"] = regression["requestId"]
		f.admin.request(t, "POST", f.path, conflict, 409)
		recovered := submit(next)
		require.False(t, recovered.UsageStale)
		require.False(t, recovered.UsageReview)
		require.Equal(t, next["observedAt"], recovered.UsageAt)
		require.Equal(t, recovered.UsageAt, recovered.UsageCheckedAt)
		require.Equal(t, next["counters"], recovered.UsageCounters)
		require.Equal(t, "340", recovered.UsedBytes)
		require.Equal(t, f.sub.Version, recovered.Version)
		require.Equal(t, recovered, submit(regression))
		checkUnread(t, f.owner, 2)
		actions := map[string]int{}
		audit := f.admin.request(t, "GET", "/api/admin/audit", nil, 200)
		events := ticketResponse[[]contract.AuditEntry](t, audit, initial["requestId"].(string),
			regression["requestId"].(string), next["requestId"].(string), sessionToken(t, f.admin))
		for _, event := range events {
			if strings.HasPrefix(event.Action, "usage.") {
				require.Equal(t, f.sub.ID, event.Subject)
				require.Contains(t, []any{initial["reason"], regression["reason"], next["reason"]}, event.Detail)
				actions[event.Action]++
			}
		}
		require.Equal(t, map[string]int{"usage.accepted": 2, "usage.regression": 1}, actions)
	})
}

func TestUsageExhaustionAndTopup(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupUsage(t, pool)
		guest := newBrowser(t, f.admin.origin)
		link := issue(t, f.owner, f.sub.ID, f.creds.Password)
		guest.request(t, "GET", link, nil, 200)
		checkUnread(t, f.owner, 3)
		active := func() int {
			t.Helper()
			return fetch[contract.AdminOverview](t, f.admin, "GET", "/api/admin/overview", nil).ActiveSubscriptions
		}
		require.Equal(t, 1, active())
		now := time.Now().UTC().Truncate(time.Second)
		limit := byteCount(t, f.sub.TotalBytes)
		report := usageSample(f.sub, now.Add(-time.Minute), strconv.FormatInt(limit-1, 10), "1")
		hidden := []string{
			report["requestId"].(string), report["reason"].(string), f.creds.Email, f.creds.Password,
			sessionToken(t, f.owner), strings.TrimPrefix(link, "/sub/"), "/sub/",
		}
		submit := func() contract.Subscription {
			t.Helper()
			return ticketResponse[contract.Subscription](t, f.admin.request(t, "POST", f.path, report, 200), hidden...)
		}
		exhausted := submit()
		require.Equal(t, "exhausted", exhausted.Status)
		require.Equal(t, f.sub.TotalBytes, exhausted.UsedBytes)
		require.Equal(t, exhausted, submit())
		require.Equal(t, exhausted, onlySubscription(t, f.owner))
		require.Zero(t, active())
		guest.request(t, "GET", link, nil, 404)
		f.owner.request(t, "POST", "/api/subscriptions/"+f.sub.ID+"/link", contract.LinkRequest{Password: f.creds.Password}, 409)
		checkUnread(t, f.owner, 4)
		feed := ticketResponse[contract.NotificationPage](t, f.owner.request(t, "GET", notificationsPath, nil, 200), hidden...)
		require.Len(t, feed.Items, 4)
		require.Equal(t, "subscription.exhausted", feed.Items[0].Kind)
		require.Equal(t, f.sub.ID, feed.Items[0].ResourceID)
		require.Equal(t, f.sub.PlanName, feed.Items[0].Label)
		checkUnread(t, f.admin, 0)

		plan := adminPlan(t, f.admin, f.sub.PlanID)
		pending := fetch[contract.Order](t, f.owner, "POST", "/api/orders", contract.Purchase{
			Kind: "topup", PlanID: f.sub.PlanID, SubscriptionID: &f.sub.ID, RequestID: rand.Text(),
		})
		require.Equal(t, f.sub.ID, payAndWait(t, f.owner, pending).SubscriptionID)
		restored := onlySubscription(t, f.owner)
		require.Equal(t, "active", restored.Status)
		require.Equal(t, f.sub.ExpiresAt, restored.ExpiresAt)
		require.Greater(t, restored.Version, f.sub.Version)
		require.Equal(t, exhausted.UsedBytes, restored.UsedBytes)
		require.Equal(t, exhausted.UsageCounters, restored.UsageCounters)
		require.Equal(t, exhausted.UsageAt, restored.UsageAt)
		require.Equal(t, limit+byteCount(t, plan.TopupBytes), byteCount(t, restored.TotalBytes))
		require.Equal(t, 1, active())
		require.Equal(t, restored, submit())
		guest.request(t, "GET", link, nil, 200)

		// Top-up advances the entitlement version, not the line counters.
		// The next report must charge only the additional byte.
		next := usageSample(f.sub, now, f.sub.TotalBytes, "1")
		f.admin.request(t, "POST", f.path, next, 409)
		require.Equal(t, restored, onlySubscription(t, f.owner))
		next["version"] = restored.Version
		current := fetch[contract.Subscription](t, f.admin, "POST", f.path, next)
		require.Equal(t, limit+1, byteCount(t, current.UsedBytes))
		require.Equal(t, "active", current.Status)
		checkUnread(t, f.owner, 6)

		// Verify the existing download credential and the client-facing
		// usage header without printing the URL in test failures.
		req, err := http.NewRequestWithContext(t.Context(), "GET", guest.origin+link, nil)
		require.True(t, err == nil, "cannot construct download request")
		resp, err := guest.client.Do(req)
		require.True(t, err == nil, "download request failed")
		defer resp.Body.Close()
		require.Equal(t, 200, resp.StatusCode)
		require.Contains(t, resp.Header.Get("Subscription-Userinfo"), "download="+current.UsedBytes+"; total="+current.TotalBytes+";")
	})
}
