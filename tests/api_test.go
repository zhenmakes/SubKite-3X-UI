// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

// Package tests exercises the running local demo through its public HTTP API.
// Set SUBKITE_TEST_URL and SUBKITE_TEST_ADMIN_URL to the two loopback origins
// of a disposable demo with its worker, and SUBKITE_TEST_ADMIN_EMAIL and
// SUBKITE_TEST_ADMIN_PASSWORD to its dedicated test administrator.
// The test leaves synthetic orders in that instance. Do not use a live store.
package tests

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"subkite.local/subscriptions/internal/contract"
)

type browser struct {
	origin string
	client *http.Client
}

func demoOrigin(raw string) (string, string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" || (u.Path != "" && u.Path != "/") ||
		(u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") {
		return "", "", false
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	if err != nil || port == 0 {
		return "", "", false
	}
	return "http://" + u.Host, net.JoinHostPort("127.0.0.1", strconv.FormatUint(port, 10)), true
}

func newBrowser(t *testing.T, raw string) *browser {
	t.Helper()
	origin, address, valid := demoOrigin(raw)
	require.True(t, valid, "test origin must be http://127.0.0.1:PORT or http://localhost:PORT")
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	// Pin even localhost to loopback, ignoring DNS overrides, proxy environment
	// variables and redirects. Never follow an absolute URL returned by the API.
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp4", address)
		},
	}
	client := &http.Client{Jar: jar, Transport: transport, Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	t.Cleanup(client.CloseIdleConnections)
	return &browser{origin: origin, client: client}
}

// Neither transport errors nor response bodies are printed because they may
// contain download URLs, session identifiers, or account data.
func (b *browser) request(t *testing.T, method, path string, payload any, statuses ...int) []byte {
	t.Helper()
	label := path
	if !strings.HasPrefix(path, "/api/") {
		label = "/sub/[redacted]"
	}
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		require.True(t, err == nil, "cannot encode %s", label)
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, b.origin+path, body)
	require.True(t, err == nil, "cannot construct %s", label)
	if method == http.MethodPost {
		req.Header.Set("Origin", b.origin)
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := b.client.Do(req)
	require.True(t, err == nil, "%s %s transport failed", method, label)
	defer response.Body.Close()
	require.Contains(t, statuses, response.StatusCode, "%s %s", method, label)
	data, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	require.True(t, err == nil, "failed to read %s", label)
	return data
}

func fetch[T any](t *testing.T, b *browser, method, path string, payload any) T {
	t.Helper()
	data := b.request(t, method, path, payload, http.StatusOK)
	var result T
	require.True(t, json.Unmarshal(data, &result) == nil, "unexpected JSON for %s %s", method, path)
	return result
}

func register(t *testing.T, b *browser) contract.Credentials {
	t.Helper()
	account := contract.Credentials{Email: "api-" + strings.ToLower(rand.Text()) + "@example.test", Password: rand.Text()}
	user := fetch[contract.User](t, b, "POST", "/api/auth/register", account)
	require.NotEmpty(t, user.ID)
	require.True(t, user.Role == "user" && user.Email == account.Email)
	current := fetch[contract.User](t, b, "GET", "/api/me", nil)
	require.Equal(t, user.ID, current.ID)
	return account
}

func onlySubscription(t *testing.T, b *browser) contract.Subscription {
	t.Helper()
	subscriptions := fetch[[]contract.Subscription](t, b, "GET", "/api/subscriptions", nil)
	require.True(t, len(subscriptions) == 1, "expected exactly one subscription, got %d", len(subscriptions))
	return subscriptions[0]
}

func readyLines(t *testing.T, lines []contract.Line) {
	t.Helper()
	require.Len(t, lines, 2)
	for _, line := range lines {
		require.NotEmpty(t, line.Code)
		require.NotEmpty(t, line.Name)
		require.Equal(t, "ready", line.Status)
	}
	require.NotEqual(t, lines[0].Code, lines[1].Code)
}

func grantPath(id string) string { return "/api/admin/orders/" + url.PathEscape(id) + "/grant" }

func grantInput(reason string, xui bool) contract.GrantInput {
	return contract.GrantInput{Reason: reason, XuiDelivery: &xui}
}

const grantReason = "isolated test entitlement"

func grantAndWait(t *testing.T, admin, owner *browser, order contract.Order) contract.Order {
	t.Helper()
	action := grantPath(order.ID)
	input := grantInput(grantReason, false)
	granted := fetch[contract.Order](t, admin, "POST", action, input)
	require.Equal(t, order.ID, granted.ID)
	require.Equal(t, "processing", granted.Status)
	require.Equal(t, new(true), granted.Gifted)
	require.Nil(t, granted.XuiDelivery)
	require.Nil(t, granted.OwnerID)
	admin.request(t, "POST", action, input, 409)
	current := awaitDelivery(t, owner, order)
	require.Equal(t, new(true), current.Gifted)
	require.Nil(t, current.OwnerID)
	require.Equal(t, granted.SubscriptionID, current.SubscriptionID)
	return current
}

func awaitDelivery(t *testing.T, b *browser, order contract.Order) contract.Order {
	t.Helper()
	path := "/api/orders/" + url.PathEscape(order.ID)
	deadline := time.Now().Add(12 * time.Second)
	for {
		current := fetch[contract.Order](t, b, "GET", path, nil)
		require.Equal(t, order.ID, current.ID)
		if current.Status == "delivered" {
			readyLines(t, current.Lines)
			require.NotEmpty(t, current.SubscriptionID)
			return current
		}
		if time.Now().After(deadline) {
			t.Fatalf("delivery timed out for %s, last status %q", order.Kind, current.Status)
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func issue(t *testing.T, b *browser, subID, password string) string {
	t.Helper()
	link := fetch[contract.DownloadLink](t, b, "POST", "/api/subscriptions/"+url.PathEscape(subID)+"/link", contract.LinkRequest{Password: password})
	u, err := url.Parse(link.URL)
	require.True(t, err == nil && strings.HasPrefix(u.Path, "/sub/") && len(u.Path) > len("/sub/"), "invalid subscription path")
	// Exercise only the same local origin, independent of the advertised host.
	return u.RequestURI()
}

func byteCount(t *testing.T, raw string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(raw, 10, 64)
	require.NoError(t, err)
	require.GreaterOrEqual(t, n, int64(0))
	return n
}

func TestLoopbackGuard(t *testing.T) {
	for _, origin := range []string{"http://localhost:8080/", "http://127.0.0.1:8080", "http://localhost:08080"} {
		_, addr, ok := demoOrigin(origin)
		require.True(t, ok)
		require.Equal(t, "127.0.0.1:8080", addr)
	}
	for _, origin := range []string{"https://localhost:443", "http://localhost", "http://localhost:0",
		"http://localhost.example.test:80", "http://localhost:80@external.test:80", "http://x@127.0.0.1:80",
		"http://127.0.0.1:99999", "http://127.0.0.1:80/not-an-origin", "http://127.0.0.1:80/?a=b"} {
		_, _, ok := demoOrigin(origin)
		require.False(t, ok)
	}
}

func TestLocalDemoLifecycle(t *testing.T) {
	origin := os.Getenv("SUBKITE_TEST_URL")
	if origin == "" {
		t.Skip("set SUBKITE_TEST_URL to a disposable loopback demo with the worker running")
	}
	adminOrigin := os.Getenv("SUBKITE_TEST_ADMIN_URL")
	_, userAddr, userOK := demoOrigin(origin)
	_, adminAddr, adminOK := demoOrigin(adminOrigin)
	require.True(t, userOK && adminOK && userAddr != adminAddr, "set distinct loopback user and admin test URLs")
	admin := newBrowser(t, adminOrigin)
	admin.request(t, "GET", "/api/plans", nil, 404)
	admin.request(t, "GET", "/api/admin/users", nil, 401)
	owner, other, downloader := newBrowser(t, origin), newBrowser(t, origin), newBrowser(t, origin)
	owner.request(t, "GET", "/api/setup", nil, 404)
	plans := fetch[[]contract.Plan](t, owner, "GET", "/api/plans", nil)
	index := slices.IndexFunc(plans, func(p contract.Plan) bool { return p.ID == "duo" })
	require.NotEqual(t, -1, index, "demo plan duo missing")
	plan := plans[index]
	require.Len(t, plan.Lines, 2)
	require.Positive(t, plan.Days)
	require.Positive(t, byteCount(t, plan.TopupBytes))
	require.Positive(t, byteCount(t, plan.QuotaBytes))
	owner.request(t, "GET", "/api/me", nil, 401)
	account := register(t, owner)
	owner.request(t, "POST", "/api/auth/logout", nil, 200)
	owner.request(t, "GET", "/api/me", nil, 401)
	owner.request(t, "POST", "/api/auth/login", account, 200)
	secondAccount := register(t, other)
	other.request(t, "GET", "/api/admin/orders", nil, 404)
	other.request(t, "GET", "/api/admin/subscriptions", nil, 404)
	admin.request(t, "POST", "/api/auth/login", secondAccount, 401)
	credentials := contract.Credentials{Email: os.Getenv("SUBKITE_TEST_ADMIN_EMAIL"), Password: os.Getenv("SUBKITE_TEST_ADMIN_PASSWORD")}
	require.True(t, credentials.Email != "" && credentials.Password != "", "set SUBKITE_TEST_ADMIN_EMAIL and SUBKITE_TEST_ADMIN_PASSWORD")
	adminUser := fetch[contract.User](t, admin, "POST", "/api/auth/login", credentials)
	require.Equal(t, "admin", adminUser.Role)

	newOrder := contract.Purchase{PlanID: plan.ID, Kind: "purchase", RequestID: rand.Text()}
	order := fetch[contract.Order](t, owner, "POST", "/api/orders", newOrder)
	require.NotEmpty(t, order.ID)
	require.Equal(t, "pending", order.Status)
	require.Equal(t, plan.PriceMinor, order.AmountMinor)
	require.Equal(t, plan.Currency, order.Currency)
	repeat := fetch[contract.Order](t, owner, "POST", "/api/orders", newOrder)
	require.Equal(t, order.ID, repeat.ID)
	path := "/api/orders/" + url.PathEscape(order.ID)
	other.request(t, "GET", path, nil, 403, 404)
	for _, client := range []*browser{owner, other, admin} {
		client.request(t, "POST", path+"/pay", nil, 404)
		client.request(t, "POST", "/api/demo/receipt", nil, 404)
		client.request(t, "POST", "/api/admin/orders/"+order.ID+"/provision", contract.Reason{Reason: grantReason}, 404)
	}
	owner.request(t, "POST", grantPath(order.ID), grantInput(grantReason, false), 404)
	other.request(t, "POST", path+"/cancel", nil, 403, 404)
	require.Empty(t, fetch[[]contract.Order](t, other, "GET", "/api/orders", nil))
	require.Empty(t, fetch[[]contract.Subscription](t, owner, "GET", "/api/subscriptions", nil))
	delivered := grantAndWait(t, admin, owner, order)
	original := onlySubscription(t, owner)
	require.Equal(t, delivered.SubscriptionID, original.ID)
	require.Equal(t, plan.ID, original.PlanID)
	require.Equal(t, "active", original.Status)
	require.False(t, original.HasLink)
	require.Equal(t, plan.QuotaBytes, original.TotalBytes)
	readyLines(t, original.Lines)
	require.Empty(t, fetch[[]contract.Subscription](t, other, "GET", "/api/subscriptions", nil))
	conflicting := contract.Purchase{PlanID: plan.ID, Kind: "topup", RequestID: newOrder.RequestID, SubscriptionID: &original.ID}
	owner.request(t, "POST", "/api/orders", conflicting, 409)

	issuePath := "/api/subscriptions/" + url.PathEscape(original.ID) + "/link"
	other.request(t, "POST", issuePath, contract.LinkRequest{Password: secondAccount.Password}, 403, 404)
	owner.request(t, "POST", issuePath, contract.LinkRequest{Password: rand.Text()}, 401, 403)
	first := issue(t, owner, original.ID, account.Password)
	require.Positive(t, len(downloader.request(t, "GET", first, nil, 200)))
	owner.request(t, "POST", issuePath, contract.LinkRequest{Password: rand.Text()}, 401, 403)
	downloader.request(t, "GET", first, nil, 200)
	current := issue(t, owner, original.ID, account.Password)
	require.True(t, first != current, "rotation reused a download token")
	downloader.request(t, "GET", first, nil, 404)
	downloader.request(t, "GET", current, nil, 200)
	list := owner.request(t, "GET", "/api/subscriptions", nil, 200)
	require.False(t, bytes.Contains(list, []byte(current)), "download credential leaked into list")

	initialExpiry, err := time.Parse(time.RFC3339Nano, original.ExpiresAt)
	require.NoError(t, err)
	total := byteCount(t, original.TotalBytes)
	for _, kind := range []string{"topup", "renew"} {
		purchase := contract.Purchase{PlanID: plan.ID, Kind: kind, RequestID: rand.Text(), SubscriptionID: &original.ID}
		next := fetch[contract.Order](t, owner, "POST", "/api/orders", purchase)
		require.Equal(t, kind, next.Kind)
		if kind == "topup" {
			require.Equal(t, plan.TopupMinor, next.AmountMinor)
			total += byteCount(t, plan.TopupBytes)
		} else {
			require.Equal(t, plan.PriceMinor, next.AmountMinor)
			total += byteCount(t, plan.QuotaBytes)
			initialExpiry = initialExpiry.Add(time.Duration(plan.Days) * 24 * time.Hour)
		}
		done := grantAndWait(t, admin, owner, next)
		require.Equal(t, original.ID, done.SubscriptionID)
		after := onlySubscription(t, owner)
		require.Equal(t, original.ID, after.ID)
		require.True(t, after.HasLink)
		require.Equal(t, total, byteCount(t, after.TotalBytes))
		require.Equal(t, original.UsedBytes, after.UsedBytes)
		expiry, err := time.Parse(time.RFC3339Nano, after.ExpiresAt)
		require.NoError(t, err)
		require.True(t, initialExpiry.Equal(expiry), "%s changed expiration incorrectly", kind)
		downloader.request(t, "GET", current, nil, 200)
	}
	newOrder.RequestID = rand.Text()
	cancel := fetch[contract.Order](t, owner, "POST", "/api/orders", newOrder)
	cancelPath := "/api/orders/" + url.PathEscape(cancel.ID)
	cancelled := fetch[contract.Order](t, owner, "POST", cancelPath+"/cancel", nil)
	require.Equal(t, "cancelled", cancelled.Status)
	admin.request(t, "POST", grantPath(cancel.ID), grantInput(grantReason, false), 409)
	require.Len(t, fetch[[]contract.Order](t, owner, "GET", "/api/orders", nil), 4)
	require.Equal(t, original.ID, onlySubscription(t, owner).ID)

	t.Run("administrative-pause", func(t *testing.T) {
		route := "/api/admin/subscriptions/" + url.PathEscape(original.ID)
		reason := contract.Reason{Reason: "isolated lifecycle test"}
		owner.request(t, "POST", route+"/pause", reason, 404)
		paused := fetch[contract.Subscription](t, admin, "POST", route+"/pause", reason)
		require.Equal(t, "paused", paused.Status)
		downloader.request(t, "GET", current, nil, 404)
		resumed := fetch[contract.Subscription](t, admin, "POST", route+"/resume", reason)
		require.Equal(t, "active", resumed.Status)
		downloader.request(t, "GET", current, nil, 200)
		t.Run("manage-users", func(t *testing.T) {
			checkAdminUsers(t, admin, adminUser, owner, account, current)
		})
		t.Run("manage-plans", func(t *testing.T) {
			checkAdminPlans(t, admin, owner)
		})
		admin.request(t, "POST", "/api/auth/logout", nil, 200)
	})
	owner.request(t, "POST", "/api/auth/logout", nil, 200)
	other.request(t, "POST", "/api/auth/logout", nil, 200)
}
