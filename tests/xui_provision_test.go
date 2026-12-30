// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"context"
	"crypto/rand"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/adapters/demopanel"
	"subkite.local/subscriptions/internal/adapters/xui"
	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/panels"
	"subkite.local/subscriptions/internal/testdb"
)

// HTTP approval records the intent and enqueues work. No worker consumes it,
// so any synchronous contact with a panel is a test failure.
type noPanelCalls struct{}

func (noPanelCalls) InspectClient(context.Context, string, string, xui.ClientTarget) (xui.ClientState, error) {
	panic("unexpected client inspection during checkout")
}

func (noPanelCalls) EnsureClient(context.Context, string, string, xui.ClientTarget) (xui.ClientState, error) {
	panic("unexpected client provisioning during checkout")
}

func (noPanelCalls) ClientLinks(context.Context, string, string, xui.ClientTarget) ([]string, error) {
	panic("unexpected link request during checkout")
}

func TestXUIProvisionHTTP(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		key, err := pool.AppSecret(ctx)
		require.NoError(t, err)
		sites := func(panelID string) (string, string) {
			t.Helper()
			orders, err := commerce.New(pool, demopanel.Panel{Pool: pool}, key, false)
			require.NoError(t, err)
			if panelID != "" {
				orders.EnableXUITest(panelID, noPanelCalls{})
			}
			return shopOrigins(t, pool, orders, key)
		}
		userURL, adminURL := sites("")
		admin, owner := newBrowser(t, adminURL), newBrowser(t, userURL)
		staff := contract.Credentials{Email: "operator@example.test", Password: rand.Text()}
		actor := fetch[contract.User](t, admin, "POST", "/api/setup", staff)
		customer := register(t, owner)
		ownerID := fetch[contract.User](t, owner, "GET", "/api/me", nil).ID

		input := panelInput()
		manager := panels.New(pool, key, inventoryReader{})
		panel, err := manager.Save(ctx, actor.ID, "", input)
		require.NoError(t, err)
		panel, err = manager.Sync(ctx, actor.ID, panel.ID, panel.Revision)
		require.NoError(t, err)
		require.NotNil(t, panel.Inventory)
		require.Equal(t, contract.InventoryReady, panel.Inventory.Status)
		for i, code := range []string{"QA", "QB"} {
			line := lineInput(code, "线路"+code)
			line["panelId"], line["inboundId"], line["panelRevision"] = panel.ID, 10+i, panel.Revision
			admin.request(t, "POST", linesPath, line, 200)
		}
		plan := fetch[contract.AdminPlan](t, admin, "POST", plansPath, linePlan("QB", "QA"))
		why := grantInput("授权隔离测试交付", true)
		private := []string{panel.ID, *input.Token, "private-prefix", "inboundId", "identityBox", why.Reason}
		hidden := append(private, panel.Name, "xuiTestPanel", "ownerId")
		buy := func(planID string) contract.Order {
			t.Helper()
			raw := owner.request(t, "POST", "/api/orders", contract.Purchase{
				Kind: "purchase", PlanID: planID, RequestID: rand.Text(),
			}, 200)
			row := ticketResponse[contract.Order](t, raw, hidden...)
			require.Equal(t, "pending", row.Status)
			require.Nil(t, row.XuiDelivery)
			return row
		}
		findAdminOrder := func(id string) contract.Order {
			t.Helper()
			raw := admin.request(t, "GET", "/api/admin/orders", nil, 200)
			for _, row := range ticketResponse[[]contract.Order](t, raw, private...) {
				if row.ID == id {
					return row
				}
			}
			t.Fatal("order missing from staff list")
			return contract.Order{}
		}
		pending := buy(plan.ID)
		path := grantPath(pending.ID)
		require.Nil(t, findAdminOrder(pending.ID).XuiTestPanel)
		raw := admin.request(t, "POST", path, why, 409)
		require.Equal(t, "restricted", ticketResponse[contract.Error](t, raw, hidden...).Code)

		// A new process can opt into the panel. Existing carts still need an
		// explicit staff approval and must never receive the panel hint.
		userURL, adminURL = sites(panel.ID)
		admin, owner = signedInBrowser(t, adminURL, staff), signedInBrowser(t, userURL, customer)
		guest, support := newBrowser(t, adminURL), supportBrowser(t, admin, userURL)
		owner.request(t, "POST", path, why, 404)
		guest.request(t, "POST", path, why, 401)
		support.request(t, "POST", path, why, 403)
		support.request(t, "GET", "/api/admin/orders", nil, 403)
		admin.request(t, "POST", grantPath(uuid.NewString()), why, 404)
		for _, reason := range []string{"", " 短 ", strings.Repeat("字", 301)} {
			admin.request(t, "POST", path, grantInput(reason, true), 400)
		}
		admin.request(t, "POST", path, map[string]any{"reason": why.Reason, "xuiDelivery": true, "panelId": panel.ID}, 400)
		require.Equal(t, &panel.Name, findAdminOrder(pending.ID).XuiTestPanel)
		public := ticketResponse[[]contract.Order](t, owner.request(t, "GET", "/api/orders", nil, 200), hidden...)
		require.Equal(t, []contract.Order{pending}, public)
		require.Empty(t, fetch[[]contract.Subscription](t, owner, "GET", "/api/subscriptions", nil))

		// The built-in demo has no mapping. Even a mapped plan must stay
		// local when the administrator explicitly chose local delivery.
		unmapped := buy("duo")
		require.Nil(t, findAdminOrder(unmapped.ID).XuiTestPanel)
		admin.request(t, "POST", grantPath(unmapped.ID), why, 409)
		demo := buy(plan.ID)
		demo = fetch[contract.Order](t, admin, "POST", grantPath(demo.ID), grantInput(grantReason, false))
		require.Equal(t, "processing", demo.Status)
		require.Equal(t, new(true), demo.Gifted)
		require.Nil(t, demo.XuiDelivery)
		require.Nil(t, findAdminOrder(demo.ID).XuiTestPanel)
		admin.request(t, "POST", grantPath(demo.ID), why, 409)

		approved := ticketResponse[contract.Order](t, admin.request(t, "POST", path, why, 200), hidden...)
		require.Equal(t, pending.ID, approved.ID)
		require.NotEmpty(t, approved.SubscriptionID)
		require.Equal(t, "processing", approved.Status)
		require.Equal(t, new(true), approved.XuiDelivery)
		require.Equal(t, new(true), approved.Gifted)
		staffView := approved
		staffView.OwnerID = &ownerID
		require.Equal(t, staffView, findAdminOrder(approved.ID))
		raw = owner.request(t, "GET", "/api/orders/"+approved.ID, nil, 200)
		require.Equal(t, approved, ticketResponse[contract.Order](t, raw, hidden...))
		admin.request(t, "POST", path, why, 409)
		audit := searchAudit(t, admin, map[string]string{"action": "order.xui_approved"})
		require.Len(t, audit.Items, 1)
		require.Equal(t, actor.Email, audit.Items[0].Actor)
		require.Equal(t, approved.ID, audit.Items[0].Subject)
		require.Equal(t, why.Reason, audit.Items[0].Detail)
		admin.request(t, "POST", panelsPath+"/"+panel.ID, contract.PanelInput{
			Name: panel.Name, Enabled: new(false), Revision: &panel.Revision, Reason: "停用正在使用的主控",
		}, 409)

		subscriptions := func(b *browser, path string) map[string]contract.Subscription {
			t.Helper()
			rows := ticketResponse[[]contract.Subscription](t, b.request(t, "GET", path, nil, 200), hidden...)
			result := make(map[string]contract.Subscription)
			for _, row := range rows {
				result[row.ID] = row
			}
			return result
		}
		subs := subscriptions(owner, "/api/subscriptions")
		require.Len(t, subs, 2)
		require.Equal(t, subs, subscriptions(admin, "/api/admin/subscriptions"))
		require.Contains(t, subs, demo.SubscriptionID)
		require.Nil(t, subs[demo.SubscriptionID].XuiDelivery)
		require.Nil(t, subs[demo.SubscriptionID].XuiSyncPending)
		sub := subs[approved.SubscriptionID]
		require.Equal(t, "provisioning", sub.Status)
		require.Equal(t, new(true), sub.XuiDelivery)
		require.Equal(t, new(false), sub.XuiSyncPending)
		require.Len(t, sub.Lines, 2)
		subPath := "/api/admin/subscriptions/" + sub.ID
		admin.request(t, "POST", subPath+"/usage", usageSample(sub, time.Now(), "1", "2"), 409)
		note := contract.Reason{Reason: why.Reason}
		paused := fetch[contract.Subscription](t, admin, "POST", subPath+"/pause", note)
		require.Equal(t, "paused", paused.Status)
		require.Equal(t, new(true), paused.XuiSyncPending)
		require.Equal(t, paused, subscriptions(owner, "/api/subscriptions")[sub.ID])

		// A second approval distinguishes account disablement from the earlier
		// pause, while the same owner's demo subscription must remain local.
		another := fetch[contract.Order](t, admin, "POST", grantPath(buy(plan.ID).ID), why)
		before := subscriptions(owner, "/api/subscriptions")
		require.Equal(t, new(false), before[another.SubscriptionID].XuiSyncPending)
		admin.request(t, "POST", "/api/admin/users/"+ownerID+"/disable", note, 200)
		owner.request(t, "GET", "/api/subscriptions", nil, 401)
		after := subscriptions(admin, "/api/admin/subscriptions")
		require.Equal(t, new(true), after[another.SubscriptionID].XuiSyncPending)
		require.Equal(t, new(true), after[sub.ID].XuiSyncPending)
		require.Equal(t, before[demo.SubscriptionID], after[demo.SubscriptionID])
	})
}
