// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"crypto/rand"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/internal/contract"
)

func checkAdminUsers(t *testing.T, admin *browser, operator contract.User, owner *browser, creds contract.Credentials, link string) {
	for _, route := range []string{"overview", "users", "plans", "audit"} {
		owner.request(t, "GET", "/api/admin/"+route, nil, 404)
	}
	users := fetch[[]contract.AdminUser](t, admin, "GET", "/api/admin/users", nil)
	idx := slices.IndexFunc(users, func(u contract.AdminUser) bool { return u.Email == creds.Email })
	require.GreaterOrEqual(t, idx, 0)
	customer := users[idx]
	require.Equal(t, "user", customer.Role)
	require.Empty(t, customer.DisabledAt)
	require.NotEmpty(t, customer.CreatedAt)
	require.Equal(t, 4, customer.Orders)
	require.Equal(t, 1, customer.Subscriptions)
	reason := contract.Reason{Reason: "test account suspension"}
	route := "/api/admin/users/" + customer.ID
	owner.request(t, "POST", route+"/disable", reason, 404)
	admin.request(t, "POST", "/api/admin/users/"+operator.ID+"/disable", reason, 409)
	admin.request(t, "POST", route+"/disable", contract.Reason{Reason: " "}, 400)
	admin.request(t, "POST", route+"/disable", reason, 200)
	admin.request(t, "POST", route+"/disable", reason, 409)
	owner.request(t, "GET", "/api/me", nil, 401)
	owner.request(t, "GET", link, nil, 404)
	owner.request(t, "POST", "/api/auth/login", creds, 401)
	overview := fetch[contract.AdminOverview](t, admin, "GET", "/api/admin/overview", nil)
	require.Contains(t, []string{"sqlite", "postgres"}, overview.Database)
	require.Positive(t, overview.DisabledUsers)
	require.GreaterOrEqual(t, overview.Users, 2)
	admin.request(t, "POST", route+"/enable", reason, 200)
	owner.request(t, "GET", "/api/me", nil, 401)
	owner.request(t, "POST", "/api/auth/login", creds, 200)
	owner.request(t, "GET", link, nil, 200)
	users = fetch[[]contract.AdminUser](t, admin, "GET", "/api/admin/users", nil)
	require.True(t, slices.ContainsFunc(users, func(u contract.AdminUser) bool {
		return u.ID == customer.ID && u.DisabledAt == ""
	}))
	events := fetch[[]contract.AuditEntry](t, admin, "GET", "/api/admin/audit", nil)
	for _, act := range []string{"user.disabled", "user.enabled"} {
		require.True(t, slices.ContainsFunc(events, func(e contract.AuditEntry) bool {
			return e.Actor == operator.Email && e.Subject == customer.ID && e.Detail == reason.Reason && e.Action == act
		}))
	}
}

func checkAdminPlans(t *testing.T, admin, owner *browser) {
	const path = "/api/admin/plans"
	off, on := false, true
	body := contract.PlanInput{
		Name: "QA " + rand.Text(), PriceMinor: "2999", Days: 15, QuotaBytes: "4294967296",
		TopupMinor: "123", TopupBytes: "1073741824", Active: &off, Reason: "create test plan",
	}
	owner.request(t, "POST", path, body, 404)
	invalid := body
	invalid.Active = nil
	admin.request(t, "POST", path, invalid, 400)
	invalid = body
	invalid.QuotaBytes = "1073741825"
	admin.request(t, "POST", path, invalid, 400)
	invalid = body
	invalid.TopupMinor = "0"
	admin.request(t, "POST", path, invalid, 400)
	plan := fetch[contract.AdminPlan](t, admin, "POST", path, body)
	require.False(t, plan.Active)
	require.NotEmpty(t, plan.ID)
	require.NotEmpty(t, plan.Revision)
	listed := func() bool {
		plans := fetch[[]contract.Plan](t, owner, "GET", "/api/plans", nil)
		return slices.ContainsFunc(plans, func(p contract.Plan) bool { return p.ID == plan.ID })
	}
	require.False(t, listed())
	change := contract.PlanUpdate{
		Name: body.Name, PriceMinor: body.PriceMinor, Days: body.Days, QuotaBytes: body.QuotaBytes,
		TopupMinor: body.TopupMinor, TopupBytes: body.TopupBytes, Active: &on, Reason: "publish for testing", Revision: plan.Revision,
	}
	route := path + "/" + plan.ID
	owner.request(t, "POST", route, change, 404)
	published := fetch[contract.AdminPlan](t, admin, "POST", route, change)
	require.True(t, published.Active)
	require.True(t, listed())
	require.NotEqual(t, plan.Revision, published.Revision)
	admin.request(t, "POST", route, change, 409)
	purchase := contract.Purchase{PlanID: plan.ID, PlanRevision: &published.Revision, Kind: "purchase", RequestID: rand.Text()}
	pending := fetch[contract.Order](t, owner, "POST", "/api/orders", purchase)
	change.Revision = published.Revision
	change.PriceMinor, change.QuotaBytes = "3999", "8589934592"
	change.Reason = "test price and quota revision"
	updated := fetch[contract.AdminPlan](t, admin, "POST", route, change)
	require.NotEqual(t, published.Revision, updated.Revision)
	purchase.RequestID = rand.Text()
	owner.request(t, "POST", "/api/orders", purchase, 409)
	change.Active, change.Revision, change.Reason = &off, updated.Revision, "remove from catalog"
	withdrawn := fetch[contract.AdminPlan](t, admin, "POST", route, change)
	require.False(t, withdrawn.Active)
	require.False(t, listed())
	purchase.PlanRevision = &withdrawn.Revision
	purchase.RequestID = rand.Text()
	owner.request(t, "POST", "/api/orders", purchase, 404, 409)
	all := fetch[[]contract.AdminPlan](t, admin, "GET", path, nil)
	require.Contains(t, all, withdrawn)

	before := fetch[contract.AdminOverview](t, admin, "GET", "/api/admin/overview", nil)
	delivered := payAndWait(t, owner, pending)
	require.Equal(t, body.PriceMinor, delivered.AmountMinor)
	subs := fetch[[]contract.Subscription](t, owner, "GET", "/api/subscriptions", nil)
	require.True(t, slices.ContainsFunc(subs, func(s contract.Subscription) bool {
		return s.ID == delivered.SubscriptionID && s.PlanID == plan.ID && s.TotalBytes == body.QuotaBytes
	}))
	after := fetch[contract.AdminOverview](t, admin, "GET", "/api/admin/overview", nil)
	require.Equal(t, before.PaidOrders+1, after.PaidOrders)
	require.Equal(t, before.ActiveSubscriptions+1, after.ActiveSubscriptions)
	require.Equal(t, byteCount(t, before.RevenueMinor)+byteCount(t, body.PriceMinor), byteCount(t, after.RevenueMinor))
	events := fetch[[]contract.AuditEntry](t, admin, "GET", "/api/admin/audit", nil)
	require.LessOrEqual(t, len(events), 100)
	for _, act := range []string{"plan.created", "plan.published", "plan.updated", "plan.unpublished"} {
		require.True(t, slices.ContainsFunc(events, func(e contract.AuditEntry) bool {
			return e.Subject == plan.ID && e.Action == act && e.Actor != "" && e.Detail != ""
		}))
	}
}
