// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/adapters/demopanel"
	"subkite.local/subscriptions/internal/adapters/xui"
	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/testdb"
)

// A single in-memory panel shared by River and the download handler.
type downloadPanel struct {
	mu      sync.Mutex
	token   string
	client  xui.ClientTarget
	writes  []bool
	reads   int
	foreign bool
	onRead  func(context.Context)
}

func (p *downloadPanel) state(want xui.ClientTarget) xui.ClientState {
	return xui.ClientState{
		Exists: p.client.UUID != "", Enabled: p.client.Enabled, UsageKnown: true,
		Matches: p.client.UUID == want.UUID && p.client.SubID == want.SubID && p.client.Email == want.Email &&
			p.client.Enabled == want.Enabled && p.client.ExpiryMS == want.ExpiryMS && p.client.Quota == want.Quota &&
			slices.Equal(p.client.InboundIDs, want.InboundIDs),
		InboundIDs: slices.Clone(p.client.InboundIDs),
	}
}

func (p *downloadPanel) InspectClient(_ context.Context, _, _ string, want xui.ClientTarget) (xui.ClientState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state(want), nil
}

func (p *downloadPanel) EnsureClient(_ context.Context, _, token string, want xui.ClientTarget) (xui.ClientState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if token != p.token || want.UUID == "" || want.SubID == "" || want.Email == "" ||
		(p.client.UUID != "" && (p.client.UUID != want.UUID || p.client.SubID != want.SubID)) {
		return xui.ClientState{}, errors.New("unexpected panel identity")
	}
	p.writes = append(p.writes, want.Enabled)
	want.InboundIDs = slices.Clone(want.InboundIDs)
	p.client = want
	return p.state(want), nil
}

func (p *downloadPanel) ClientLinks(ctx context.Context, _, token string, want xui.ClientTarget) ([]string, error) {
	p.mu.Lock()
	p.reads++
	allowed := token == p.token && want.Enabled && p.state(want).Matches
	foreign, hook := p.foreign, p.onRead
	p.onRead = nil
	p.mu.Unlock()
	if !allowed {
		return nil, errors.New("inactive or mismatched account")
	}
	if hook != nil {
		hook(ctx)
	}
	id := want.UUID
	if foreign {
		id = uuid.NewString()
	}
	// The simulated panel uses inbound ID order, opposite the plan order.
	return []string{
		"vless://" + want.UUID + "@alpha.example.test:443?security=tls&type=tcp#" + want.Email,
		"vless://" + id + "@beta.example.test:8443?type=ws&security=tls&path=%2Fws#" + want.SubID,
	}, nil
}

// Return no raw request errors: they may include the bearer URL. The caller
// can also run this transport in a goroutine without invoking testing.T there.
type downloadResponse struct {
	status int
	header http.Header
	body   []byte
}

func readXUIDownload(ctx context.Context, b *browser, path string) downloadResponse {
	req, err := http.NewRequestWithContext(ctx, "GET", b.origin+path, nil)
	if err != nil {
		return downloadResponse{}
	}
	res, err := b.client.Do(req)
	if err != nil {
		return downloadResponse{}
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return downloadResponse{}
	}
	return downloadResponse{res.StatusCode, res.Header, raw}
}

func TestXUIDownloadHTTP(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		input := panelInput()
		setup, _, seed := inventoryFixture(t, pool, input)
		panel := seed()
		key, err := pool.AppSecret(ctx)
		require.NoError(t, err)
		memory := &downloadPanel{token: *input.Token}
		service, err := commerce.New(pool, demopanel.Panel{Pool: pool}, key, true)
		require.NoError(t, err)
		service.EnableXUITest(panel.ID, memory)
		startWorker(t, service)
		userURL, adminURL := shopOrigins(t, pool, service, key)
		owner, guest := newBrowser(t, userURL), newBrowser(t, userURL)
		admin := newBrowser(t, adminURL)
		admin.client.Jar = setup.client.Jar // Same staff host and database.
		customer := register(t, owner)
		ownerID := fetch[contract.User](t, owner, "GET", "/api/me", nil).ID
		for i, code := range []string{"QA", "QB"} {
			line := lineInput(code, "线路"+code)
			line["panelId"], line["inboundId"], line["panelRevision"] = panel.ID, 10+i, panel.Revision
			admin.request(t, "POST", linesPath, line, 200)
		}
		plan := fetch[contract.AdminPlan](t, admin, "POST", plansPath, linePlan("QB", "QA"))
		buy := func() contract.Order {
			t.Helper()
			return fetch[contract.Order](t, owner, "POST", "/api/orders", contract.Purchase{
				Kind: "purchase", PlanID: plan.ID, RequestID: rand.Text(),
			})
		}
		reason := contract.Reason{Reason: "本机隔离交付测试"}
		grant := grantInput(reason.Reason, true)
		cancelled := buy()
		owner.request(t, "POST", "/api/orders/"+cancelled.ID+"/cancel", nil, 200)
		admin.request(t, "POST", grantPath(cancelled.ID), grant, 409)
		require.Empty(t, fetch[[]contract.Subscription](t, owner, "GET", "/api/subscriptions", nil))
		guest.request(t, "GET", "/sub/"+cancelled.ID, nil, 404)

		order := buy()
		approved := fetch[contract.Order](t, admin, "POST", grantPath(order.ID), grant)
		require.Equal(t, new(true), approved.XuiDelivery)
		require.Equal(t, new(true), approved.Gifted)
		deadline := time.Now().Add(12 * time.Second)
		for {
			current := fetch[contract.Order](t, owner, "GET", "/api/orders/"+order.ID, nil)
			if current.Status == "delivered" {
				readyLines(t, current.Lines)
				break
			}
			require.Equal(t, "processing", current.Status)
			require.True(t, time.Now().Before(deadline), "delivery timed out")
			time.Sleep(100 * time.Millisecond)
		}
		sub := onlySubscription(t, owner)
		require.Equal(t, "active", sub.Status)
		require.Equal(t, approved.SubscriptionID, sub.ID)
		require.Equal(t, new(false), sub.XuiSyncPending)
		memory.mu.Lock()
		target, writes := memory.client, slices.Clone(memory.writes)
		memory.mu.Unlock()
		require.Equal(t, []bool{false, true}, writes)
		require.Equal(t, []int{11, 10}, target.InboundIDs)
		require.Equal(t, byteCount(t, sub.TotalBytes), target.Quota)
		require.Positive(t, target.ExpiryMS)

		linkPath := "/api/subscriptions/" + sub.ID + "/link"
		guest.request(t, "POST", linkPath, linkChange(customer.Password, "0"), 401)
		other := newBrowser(t, userURL)
		otherCreds := register(t, other)
		other.request(t, "POST", linkPath, linkChange(otherCreds.Password, "0"), 404)
		link := issue(t, owner, sub.ID, customer.Password)
		secrets := []string{target.Email, target.SubID, *input.Token, "private-prefix",
			customer.Password, strings.TrimPrefix(link, "/sub/")}
		checkPrivate := func(raw []byte, extra ...string) {
			t.Helper()
			for _, value := range append(slices.Clone(secrets), extra...) {
				require.False(t, bytes.Contains(raw, []byte(value)), "private value in response")
			}
		}
		for _, raw := range [][]byte{
			owner.request(t, "GET", "/api/subscriptions", nil, 200),
			owner.request(t, "GET", "/api/orders", nil, 200),
			admin.request(t, "GET", "/api/admin/subscriptions", nil, 200),
			admin.request(t, "GET", "/api/admin/audit", nil, 200),
			owner.request(t, "GET", notificationsPath, nil, 200),
		} {
			checkPrivate(raw, target.UUID, "vless://", "/sub/")
		}
		raw := readXUIDownload(ctx, guest, link)
		require.Equal(t, 200, raw.status)
		require.Contains(t, raw.header.Get("Content-Type"), "application/yaml")
		require.Contains(t, raw.header.Get("Cache-Control"), "no-store")
		require.Contains(t, raw.header.Get("Subscription-Userinfo"), "total="+sub.TotalBytes+";")
		checkPrivate(raw.body, panel.ID, panel.Name, reason.Reason)
		var config struct {
			Proxies []struct {
				Name, Server, UUID string
				Port               int
			}
			Groups []struct {
				Name, Type string
				Proxies    []string
			} `yaml:"proxy-groups"`
		}
		require.True(t, yaml.Unmarshal(raw.body, &config) == nil)
		require.Len(t, config.Proxies, 2)
		require.Len(t, config.Groups, 1)
		require.Equal(t, "PROXY", config.Groups[0].Name)
		require.Equal(t, "select", config.Groups[0].Type)
		require.Equal(t, []string{"线路QB", "线路QA"}, config.Groups[0].Proxies)
		require.True(t, bytes.Equal(raw.body, guest.request(t, "GET", link+"?format=mihomo", nil, 200)))

		text := readXUIDownload(ctx, guest, link+"?format=base64")
		require.Equal(t, 200, text.status)
		require.Contains(t, text.header.Get("Content-Type"), "text/plain")
		require.Equal(t, raw.header.Get("Subscription-Userinfo"), text.header.Get("Subscription-Userinfo"))
		decoded, err := base64.StdEncoding.Strict().DecodeString(string(text.body))
		require.NoError(t, err)
		checkPrivate(decoded, panel.ID, panel.Name, reason.Reason)
		rows := strings.Split(string(decoded), "\n")
		require.Len(t, rows, 2)
		for i, want := range []struct {
			name, host string
			port       int
		}{{"线路QB", "beta.example.test", 8443}, {"线路QA", "alpha.example.test", 443}} {
			proxy := config.Proxies[i]
			require.True(t, proxy.Name == want.name && proxy.Server == want.host && proxy.Port == want.port && proxy.UUID == target.UUID)
			u, err := url.Parse(rows[i])
			require.True(t, err == nil && u.Scheme == "vless" && u.User.Username() == target.UUID &&
				u.Hostname() == want.host && u.Fragment == want.name)
		}

		// A different remote identity invalidates the whole download.
		memory.mu.Lock()
		memory.foreign = true
		memory.mu.Unlock()
		checkPrivate(guest.request(t, "GET", link, nil, 503), target.UUID, "vless://")
		memory.mu.Lock()
		memory.foreign = false
		reads := memory.reads
		memory.mu.Unlock()
		guest.request(t, "GET", link+"?format=unknown", nil, 400)
		guest.request(t, "GET", "/sub/"+base64.RawURLEncoding.EncodeToString(make([]byte, 32)), nil, 404)
		admin.request(t, "GET", link, nil, 404)
		memory.mu.Lock()
		noLookup := memory.reads == reads
		memory.mu.Unlock()
		require.True(t, noLookup, "invalid requests must not reach the panel")

		// Revoke while the remote read is in flight. No stale body may escape.
		started, release := make(chan struct{}), make(chan struct{})
		memory.mu.Lock()
		memory.onRead = func(ctx context.Context) {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
		memory.mu.Unlock()
		done := make(chan downloadResponse, 1)
		go func() { done <- readXUIDownload(ctx, guest, link) }()
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("download did not reach the simulated panel")
		}
		owner.request(t, "POST", linkPath+"/revoke", linkChange(customer.Password, "1"), 200)
		close(release)
		result := <-done
		require.Equal(t, 404, result.status)
		checkPrivate(result.body, target.UUID, "vless://")
		guest.request(t, "GET", link+"?format=base64", nil, 404)

		next := issue(t, owner, sub.ID, customer.Password)
		guest.request(t, "GET", next, nil, 200)
		guest.request(t, "GET", link, nil, 404)
		adminPath := "/api/admin/subscriptions/" + sub.ID
		admin.request(t, "POST", adminPath+"/pause", reason, 200)
		guest.request(t, "GET", next, nil, 404)
		owner.request(t, "POST", linkPath, linkChange(customer.Password, "2"), 409)
		admin.request(t, "POST", adminPath+"/resume", reason, 200)
		// The remote state has not been confirmed after the local resume.
		guest.request(t, "GET", next, nil, 503)
		admin.request(t, "POST", "/api/admin/users/"+ownerID+"/disable", reason, 200)
		guest.request(t, "GET", next, nil, 404)
	})
}
