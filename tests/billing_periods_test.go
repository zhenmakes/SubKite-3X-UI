// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/testdb"
)

func periodPlan() map[string]any {
	body := linePlan()
	body["days"] = 0
	body["periods"] = contract.BillingPeriods{
		{Months: 3, PriceMinor: "4500"}, {Months: 1, PriceMinor: "1600"},
	}
	return body
}

func TestBillingPeriodCatalog(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		for _, invalid := range []any{
			nil, contract.BillingPeriods{},
			contract.BillingPeriods{{Months: 1, PriceMinor: "99"}, {Months: 1, PriceMinor: "100"}},
			contract.BillingPeriods{{Months: 2, PriceMinor: "99"}},
			contract.BillingPeriods{{Months: 3, PriceMinor: "0"}},
			contract.BillingPeriods{{Months: 3, PriceMinor: "100000000"}},
			json.RawMessage(`[{"months":3,"priceMinor":"99","discount":true}]`),
		} {
			bad := periodPlan()
			bad["periods"] = invalid
			f.admin.request(t, "POST", plansPath, bad, 400)
		}
		bad := periodPlan()
		bad["days"] = 30
		f.admin.request(t, "POST", plansPath, bad, 400)
		for _, key := range []string{"days", "priceMinor"} {
			bad = periodPlan()
			delete(bad, key)
			f.admin.request(t, "POST", plansPath, bad, 400)
		}

		// The shortest period is authoritative even with an outdated display price.
		body := periodPlan()
		plan := fetch[contract.AdminPlan](t, f.admin, "POST", plansPath, body)
		want := contract.BillingPeriods{{Months: 1, PriceMinor: "1600"}, {Months: 3, PriceMinor: "4500"}}
		require.Equal(t, &want, plan.Periods)
		require.Zero(t, plan.Days)
		require.Equal(t, "1600", plan.PriceMinor)
		require.Equal(t, plan, adminPlan(t, f.admin, plan.ID))
		public := fetch[[]contract.Plan](t, f.guest, "GET", "/api/plans", nil)
		require.True(t, slices.ContainsFunc(public, func(p contract.Plan) bool {
			return p.ID == plan.ID && p.Days == 0 && p.PriceMinor == plan.PriceMinor &&
				p.Periods != nil && slices.Equal(*p.Periods, want)
		}))
		path := plansPath + "/" + plan.ID
		body["revision"], body["periods"] = plan.Revision, want
		require.Equal(t, plan, fetch[contract.AdminPlan](t, f.admin, "POST", path, body))
		audit := fetch[[]contract.AuditEntry](t, f.admin, "GET", "/api/admin/audit", nil)
		require.NotEmpty(t, audit)
		require.Equal(t, plan.ID, audit[0].Subject)
		require.Contains(t, audit[0].Detail, "1600分/1个月、4500分/3个月，每月 4 GiB")

		// Both explicit changes and edits by clients predating periods must fail.
		fixed := linePlan()
		fixed["periods"] = contract.BillingPeriods{}
		legacy := fetch[contract.AdminPlan](t, f.admin, "POST", plansPath, fixed)
		require.Nil(t, legacy.Periods)
		require.Equal(t, 30, legacy.Days)
		fixed["revision"] = plan.Revision
		f.admin.request(t, "POST", path, fixed, 409)
		delete(fixed, "periods")
		f.admin.request(t, "POST", path, fixed, 409)
		body["revision"] = legacy.Revision
		f.admin.request(t, "POST", plansPath+"/"+legacy.ID, body, 409)
		require.Equal(t, plan, adminPlan(t, f.admin, plan.ID))
		require.Equal(t, legacy, adminPlan(t, f.admin, legacy.ID))
		for _, months := range []any{nil, 0, 1} {
			f.owner.request(t, "POST", "/api/orders", map[string]any{
				"planId": legacy.ID, "kind": "purchase", "requestId": rand.Text(), "months": months,
			}, 400)
		}
	})
}

func TestBillingPeriodCheckout(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		body := periodPlan()
		plan := fetch[contract.AdminPlan](t, f.admin, "POST", plansPath, body)
		request := contract.Purchase{PlanID: plan.ID, Kind: "purchase", PlanRevision: &plan.Revision, RequestID: rand.Text()}
		f.owner.request(t, "POST", "/api/orders", request, 400)
		duplicate := fmt.Sprintf(`{"planId":%q,"kind":"purchase","requestId":%q,"months":1,"months":3}`, plan.ID, request.RequestID)
		f.owner.request(t, "POST", "/api/orders", json.RawMessage(duplicate), 400)
		request.Months = new(6)
		f.owner.request(t, "POST", "/api/orders", request, 400)
		request.Months = new(1)
		pending := fetch[contract.Order](t, f.owner, "POST", "/api/orders", request)
		require.Equal(t, "1600", pending.AmountMinor)
		require.Equal(t, new(1), pending.Months)
		require.Equal(t, &plan.QuotaBytes, pending.MonthlyQuotaBytes)
		request.Months = new(3)
		f.owner.request(t, "POST", "/api/orders", request, 409)

		// A different term, price and quota can be published before the grant.
		change := periodPlan()
		change["revision"], change["quotaBytes"] = plan.Revision, "8589934592"
		change["periods"] = contract.BillingPeriods{{Months: 3, PriceMinor: "4700"}}
		revised := fetch[contract.AdminPlan](t, f.admin, "POST", plansPath+"/"+plan.ID, change)
		require.NotEqual(t, plan.Revision, revised.Revision)
		request.Months = new(1)
		require.Equal(t, pending, fetch[contract.Order](t, f.owner, "POST", "/api/orders", request))
		request.RequestID = rand.Text()
		f.owner.request(t, "POST", "/api/orders", request, 409)
		delivered := grantAndWait(t, f.admin, f.owner, pending)
		require.Equal(t, pending.Months, delivered.Months)
		require.Equal(t, pending.MonthlyQuotaBytes, delivered.MonthlyQuotaBytes)
		sub := onlySubscription(t, f.owner)
		require.Equal(t, plan.QuotaBytes, sub.TotalBytes)
		require.Equal(t, &plan.QuotaBytes, sub.MonthlyQuotaBytes)
		require.Nil(t, sub.NextResetAt) // The first boundary is also the expiry.

		request.Kind, request.SubscriptionID, request.PlanRevision = "renew", &sub.ID, &revised.Revision
		request.Months = nil
		f.owner.request(t, "POST", "/api/orders", request, 400)
		request.Months = new(3)
		renew := fetch[contract.Order](t, f.owner, "POST", "/api/orders", request)
		require.Equal(t, "4700", renew.AmountMinor)
		require.Equal(t, new(3), renew.Months)
		require.Equal(t, &plan.QuotaBytes, renew.MonthlyQuotaBytes)
		grantAndWait(t, f.admin, f.owner, renew)
		extended := onlySubscription(t, f.owner)
		require.Equal(t, &sub.ExpiresAt, extended.NextResetAt)
		require.NotEqual(t, sub.ExpiresAt, extended.ExpiresAt)
		require.Equal(t, sub.TotalBytes, extended.TotalBytes)
		orders := fetch[[]contract.Order](t, f.admin, "GET", "/api/admin/orders", nil)
		require.Len(t, orders, 2)
		for _, o := range orders {
			require.Equal(t, &plan.QuotaBytes, o.MonthlyQuotaBytes)
			require.NotNil(t, o.Months)
		}

		request.Kind, request.RequestID = "topup", rand.Text()
		f.owner.request(t, "POST", "/api/orders", request, 400)
		request.Months = nil
		extra := fetch[contract.Order](t, f.owner, "POST", "/api/orders", request)
		require.Nil(t, extra.Months)
		require.Nil(t, extra.MonthlyQuotaBytes)
		require.Equal(t, plan.TopupMinor, extra.AmountMinor)
		grantAndWait(t, f.admin, f.owner, extra)
		topped := onlySubscription(t, f.owner)
		require.Equal(t, extended.NextResetAt, topped.NextResetAt)
		require.Equal(t, extended.MonthlyQuotaBytes, topped.MonthlyQuotaBytes)
		require.Equal(t, byteCount(t, sub.TotalBytes)+byteCount(t, plan.TopupBytes), byteCount(t, topped.TotalBytes))
	})
}

func TestBillingPeriodUsage(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		plan := fetch[contract.AdminPlan](t, f.admin, "POST", plansPath, periodPlan())
		order := fetch[contract.Order](t, f.owner, "POST", "/api/orders", contract.Purchase{
			PlanID: plan.ID, Kind: "purchase", RequestID: rand.Text(), Months: new(3),
		})
		grantAndWait(t, f.admin, f.owner, order)
		sub := onlySubscription(t, f.owner)
		require.NotNil(t, sub.NextResetAt)
		link := issue(t, f.owner, sub.ID, f.creds.Password)
		path := "/api/admin/subscriptions/" + sub.ID + "/usage"
		now := time.Now().UTC().Truncate(time.Microsecond)
		f.admin.request(t, "POST", path, usageSample(sub, now, "100", "200"), 200)
		// Make a reset due without waiting for the scheduler. The next report
		// carries lifetime counters and must charge only the new 45 bytes.
		boundary := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
		_, err := pool.ExecContext(t.Context(), `UPDATE subscriptions SET cycle_anchor_at=$2,
			next_reset_at=$3 WHERE id=$1`, sub.ID, boundary.AddDate(0, -1, 0), boundary)
		require.NoError(t, err)
		report := usageSample(sub, now.Add(time.Second), "130", "215")
		current := fetch[contract.Subscription](t, f.admin, "POST", path, report)
		require.Equal(t, "45", current.UsedBytes)
		require.Equal(t, plan.QuotaBytes, current.TotalBytes)
		require.Equal(t, report["counters"], current.UsageCounters)
		require.Equal(t, current, onlySubscription(t, f.owner))
		require.Equal(t, []contract.Subscription{current}, fetch[[]contract.Subscription](t, f.admin, "GET", "/api/admin/subscriptions", nil))
		res := readXUIDownload(t.Context(), f.guest, link)
		require.Equal(t, 200, res.status)
		require.Contains(t, res.header.Get("Subscription-Userinfo"), "download=45; total="+plan.QuotaBytes+";")
	})
}
