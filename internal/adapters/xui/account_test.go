// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package xui

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func testTarget() ClientTarget {
	return ClientTarget{
		Email: "sk-" + strings.Repeat("a", 32), UUID: "40000000-0000-4000-8000-000000000001",
		SubID: strings.Repeat("b", 16), InboundIDs: []int{7, 3},
		Enabled: true, Quota: 100 << 30, ExpiryMS: 4102444800000,
	}
}

type exchange struct {
	route string
	body  any // nil denotes a GET
	reply string
}

const (
	absentReply  = `{"success":false,"msg":"读取 (record not found)","obj":null}`
	appliedReply = `{"success":true,"obj":{"nodePending":false,"nodeResults":[{"nodeId":7,"status":"applied"}]}}`
)

func jsonString(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic("invalid fixture")
	}
	return string(b)
}

func clientFixture(t *testing.T, steps ...exchange) Client {
	t.Helper()
	var calls atomic.Int32
	t.Cleanup(func() {
		require.Equal(t, len(steps), int(calls.Load()))
	})
	return localClient(t, func(w http.ResponseWriter, r *http.Request) {
		i := int(calls.Add(1)) - 1
		if i >= len(steps) {
			t.Error("unexpected request")
			return
		}
		step := steps[i]
		if r.URL.RequestURI() != "/hidden/panel/api/clients/"+step.route ||
			r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("Accept") != "application/json" {
			t.Errorf("unexpected route or headers on request %d", i)
			return
		}
		if step.body == nil {
			if r.Method != http.MethodGet {
				t.Errorf("expected GET at step %d", i)
			}
		} else {
			var got, want any
			raw, err := io.ReadAll(r.Body)
			if err != nil || r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" ||
				json.Unmarshal(raw, &got) != nil || json.Unmarshal([]byte(jsonString(step.body)), &want) != nil ||
				!reflect.DeepEqual(got, want) {
				t.Errorf("unexpected write at step %d", i)
			}
		}
		fmt.Fprint(w, step.reply)
	})
}

func detailWith(w ClientTarget, key string, value any) exchange {
	record := map[string]any{
		"id": 81, "email": w.Email, "uuid": w.UUID, "subId": w.SubID,
		"totalGB": w.Quota, "expiryTime": w.ExpiryMS, "enable": w.Enabled, "flow": "keep",
	}
	detail := map[string]any{
		"client": record, "inboundIds": w.InboundIDs, "usedTraffic": 30,
		"externalLinks": []string{}, "tunnelAllowedIPs": map[int]string{},
	}
	if _, ok := detail[key]; ok {
		detail[key] = value
	} else if key != "" {
		record[key] = value
	}
	return exchange{route: "get/" + w.Email, reply: jsonString(map[string]any{"success": true, "obj": detail})}
}

func lookup(w ClientTarget) exchange {
	return detailWith(w, "", nil)
}

func traffic(w ClientTarget, up, down int64) exchange {
	return exchange{route: "traffic/" + w.Email, reply: jsonString(map[string]any{"success": true, "obj": map[string]any{
		"email": w.Email, "uuid": w.UUID, "subId": w.SubID, "up": up, "down": down, "inboundId": 7,
		"total": w.Quota, "expiryTime": w.ExpiryMS, "enable": w.Enabled,
	}})}
}

func add(w ClientTarget) exchange {
	return exchange{route: "add", body: map[string]any{
		"client": map[string]any{"email": w.Email, "id": w.UUID, "subId": w.SubID, "enable": w.Enabled,
			"totalGB": w.Quota, "expiryTime": w.ExpiryMS},
		"inboundIds": w.InboundIDs,
	}, reply: appliedReply}
}

func update(w ClientTarget) exchange {
	return exchange{route: "update/" + w.Email, body: map[string]any{
		"enable": w.Enabled, "totalGB": w.Quota, "expiryTime": w.ExpiryMS,
	}, reply: appliedReply}
}

func TestDedicatedClientLifecycle(t *testing.T) {
	active := testTarget()
	prepared := active
	prepared.Enabled, prepared.ExpiryMS = false, 0
	renewed := active
	renewed.Quota += 50 << 30
	renewed.ExpiryMS += 86400000
	renewed.InboundIDs = []int{3, 7}
	paused := renewed
	paused.Enabled = false
	c := clientFixture(t,
		exchange{route: "get/" + active.Email, reply: absentReply}, add(prepared), lookup(prepared),
		lookup(prepared), // idempotent prepare
		lookup(prepared), update(active), lookup(active),
		lookup(active), traffic(active, 10, 20), // shared traffic
		lookup(active), update(renewed), lookup(renewed),
		lookup(renewed), // another read, no downgrade
		lookup(renewed), // no change even if attachments are in a different order
		lookup(renewed), exchange{route: "update/" + paused.Email, body: map[string]any{"enable": false}, reply: appliedReply}, lookup(paused),
		lookup(paused), update(renewed), lookup(renewed),
	)
	ensure := func(w ClientTarget) {
		t.Helper()
		state, err := c.EnsureClient(t.Context(), base, token, w)
		require.NoError(t, err)
		require.True(t, state.Exists && state.Matches)
		require.Equal(t, w.Enabled, state.Enabled)
		require.ElementsMatch(t, w.InboundIDs, state.InboundIDs)
	}
	ensure(prepared)
	ensure(prepared)
	ensure(active)
	state, err := c.InspectClient(t.Context(), base, token, active)
	require.NoError(t, err)
	require.True(t, state.UsageKnown)
	require.EqualValues(t, 10, state.Uploaded)
	require.EqualValues(t, 20, state.Downloaded)
	ensure(renewed)
	_, err = c.EnsureClient(t.Context(), base, token, prepared)
	require.ErrorIs(t, err, invalid)
	reordered := renewed
	reordered.InboundIDs = active.InboundIDs
	ensure(reordered)
	ensure(paused)
	ensure(renewed)
}

func TestPartialCreateOnlyAttachesMissing(t *testing.T) {
	want := testTarget()
	want.ExpiryMS, want.Enabled = 0, false
	partial := want
	partial.InboundIDs = []int{7}
	create := add(want)
	create.reply = `{"success":false,"msg":"sensitive","obj":{"nodeResults":[{"nodeId":1,"status":"failed"}]}}`
	c := clientFixture(t,
		exchange{route: "get/" + want.Email, reply: absentReply}, create, lookup(partial),
		lookup(partial), exchange{route: want.Email + "/attach", body: map[string]any{"inboundIds": []int{3}}, reply: appliedReply}, lookup(want),
	)
	state, err := c.EnsureClient(t.Context(), base, token, want)
	require.ErrorIs(t, err, pending)
	require.False(t, state.Matches)
	require.Equal(t, []int{7}, state.InboundIDs)
	want.ForceApply = true // a worker recovered an unconfirmed partial creation
	state, err = c.EnsureClient(t.Context(), base, token, want)
	require.NoError(t, err)
	require.True(t, state.Matches)
}

func TestPauseDoesNotExpandAccess(t *testing.T) {
	want := testTarget()
	want.Enabled = false
	want.ExistingOnly = true
	partial := want
	partial.InboundIDs = []int{3}
	current := partial
	current.Enabled = true
	c := clientFixture(t,
		exchange{route: "get/" + want.Email, reply: absentReply},
		lookup(current), // skip the separate traffic request before suspension
		lookup(current), exchange{route: "update/" + want.Email, body: map[string]any{"enable": false}, reply: appliedReply}, lookup(partial),
		lookup(partial),
	)
	missing, err := c.EnsureClient(t.Context(), base, token, want)
	require.NoError(t, err)
	require.False(t, missing.Exists)
	live, err := c.InspectClient(t.Context(), base, token, want)
	require.NoError(t, err)
	require.True(t, live.Enabled)
	require.False(t, live.UsageKnown)
	for range 2 {
		got, err := c.EnsureClient(t.Context(), base, token, want)
		require.NoError(t, err)
		require.True(t, got.Exists)
		require.False(t, got.Enabled || got.Matches)
		require.Equal(t, []int{3}, got.InboundIDs)
	}
}

func TestCycleRolloverReplaysOnlyAbsoluteQuota(t *testing.T) {
	old := testTarget()
	want := old
	want.ExistingOnly, want.PreviousQuota = true, old.Quota
	want.Quota -= 20 << 30
	unconfirmed := update(want)
	unconfirmed.reply = `{"success":true,"obj":{"nodePending":true}}`
	c := clientFixture(t,
		lookup(old), unconfirmed, lookup(want),
		lookup(want), update(want), lookup(want),
		lookup(want),
	)
	got, err := c.EnsureClient(t.Context(), base, token, want)
	require.ErrorIs(t, err, pending)
	require.False(t, got.Matches)
	for _, force := range []bool{true, false} {
		want.ForceApply = force
		got, err = c.EnsureClient(t.Context(), base, token, want)
		require.NoError(t, err)
		require.True(t, got.Matches && got.Enabled)
	}
}

func TestCycleRolloverRejectsDrift(t *testing.T) {
	old := testTarget()
	want := old
	want.ExistingOnly, want.PreviousQuota, want.ForceApply = true, old.Quota, true
	want.Quota -= 20 << 30
	for _, read := range []exchange{
		{route: "get/" + old.Email, reply: absentReply},
		detailWith(old, "totalGB", want.Quota-1),
		detailWith(old, "totalGB", old.Quota+1),
		detailWith(old, "expiryTime", old.ExpiryMS-1),
		detailWith(old, "expiryTime", old.ExpiryMS+1),
		detailWith(old, "inboundIds", []int{7}),
		detailWith(old, "uuid", "other"),
	} {
		c := clientFixture(t, read)
		_, err := c.EnsureClient(t.Context(), base, token, want)
		require.ErrorIs(t, err, invalid)
	}
}

func TestUpdateGrantWhileDisabled(t *testing.T) {
	old := testTarget()
	paused := old
	paused.Enabled, paused.ExistingOnly, paused.PreviousQuota = false, true, old.Quota
	paused.Quota -= 10 << 30
	renewed := paused
	renewed.PreviousQuota, renewed.UpdateDisabled = 0, true
	renewed.ExpiryMS += 86400000
	topup := renewed
	topup.Quota++
	next := topup
	next.Quota++
	c := clientFixture(t,
		lookup(old), traffic(old, 10, 20),
		lookup(old), update(paused), lookup(paused),
		lookup(paused), update(renewed), lookup(renewed),
		lookup(renewed), update(topup), lookup(topup),
		lookup(topup),                              // stale grant cannot reduce the quota
		lookup(topup), update(next), lookup(topup), // readback still shows the old quota
	)
	got, err := c.InspectClient(t.Context(), base, token, paused)
	require.NoError(t, err)
	require.True(t, got.UsageKnown)
	for _, want := range []ClientTarget{paused, renewed, topup} {
		got, err = c.EnsureClient(t.Context(), base, token, want)
		require.NoError(t, err)
		require.True(t, got.Matches)
		require.False(t, got.Enabled)
	}
	_, err = c.EnsureClient(t.Context(), base, token, renewed)
	require.ErrorIs(t, err, invalid)
	got, err = c.EnsureClient(t.Context(), base, token, next)
	require.ErrorIs(t, err, pending)
	require.False(t, got.Matches)
}

func TestExistingOnlyRechecksImmediatelyBeforeWriting(t *testing.T) {
	want := testTarget()
	want.ExistingOnly = true
	partial := want
	partial.InboundIDs = []int{7}
	prepared := want
	prepared.Enabled, prepared.ExpiryMS = false, 0
	renewed := want
	renewed.Quota++
	renewed.ExpiryMS++
	gone := exchange{route: "get/" + want.Email, reply: absentReply}
	c := clientFixture(t,
		lookup(want), traffic(want, 10, 20), gone, // a sampler already observed the client
		lookup(partial), gone, // neither force nor prepare may recreate it
		lookup(prepared), update(want), lookup(want),
		lookup(want), update(renewed), lookup(renewed),
	)
	initial, err := c.InspectClient(t.Context(), base, token, want)
	require.NoError(t, err)
	require.True(t, initial.Matches)
	got, err := c.EnsureClient(t.Context(), base, token, want)
	require.ErrorIs(t, err, invalid)
	require.False(t, got.Exists)
	force := want
	force.ForceApply = true
	got, err = c.EnsureClient(t.Context(), base, token, force)
	require.ErrorIs(t, err, invalid)
	require.Equal(t, []int{7}, got.InboundIDs)
	_, err = c.EnsureClient(t.Context(), base, token, prepared)
	require.ErrorIs(t, err, invalid)
	for _, target := range []ClientTarget{want, renewed} {
		got, err = c.EnsureClient(t.Context(), base, token, target)
		require.NoError(t, err)
		require.True(t, got.Matches)
	}
}

func TestUnconfirmedClientWrite(t *testing.T) {
	for _, reply := range []string{
		`{"success":true,"obj":{"nodePending":true}}`,
		`{"success":true,"obj":{"nodeResults":[{"status":"failed"}]}}`,
		`{"success":true,"obj":{"nodeResults":[{"status":"pending"}]}}`,
		`{"success":false,"msg":"sensitive"}`,
		"truncated",
	} {
		want := testTarget()
		old := want
		old.Quota--
		op := update(want)
		op.reply = reply
		c := clientFixture(t, lookup(old), op, lookup(want), lookup(want), update(want), lookup(want))
		state, err := c.EnsureClient(t.Context(), base, token, want)
		require.EqualError(t, err, "pending")
		require.Equal(t, "pending", ErrorCode(err))
		require.False(t, state.Matches)
		want.ForceApply = true
		state, err = c.EnsureClient(t.Context(), base, token, want)
		require.NoError(t, err)
		require.True(t, state.Matches)
	}
}

func TestDeferredPushOnlyConfirmsDisabledPreparation(t *testing.T) {
	const deferred = `{"success":true,"obj":{"nodePending":true,"nodeResults":[{"nodeId":7,"status":"pending","reason":"deferred"}]}}`
	want := testTarget()
	prepared := want
	prepared.Enabled, prepared.ExpiryMS = false, 0
	create := add(prepared)
	create.reply = deferred
	activate := update(want)
	activate.reply = deferred
	want.ExistingOnly = true
	paused := want
	paused.Enabled = false
	stop := exchange{route: "update/" + paused.Email, body: map[string]any{"enable": false}, reply: deferred}
	c := clientFixture(t,
		exchange{route: "get/" + want.Email, reply: absentReply}, create, lookup(prepared),
		lookup(prepared), activate, lookup(want),
		lookup(want), update(want), lookup(want),
		lookup(want), stop, lookup(paused),
	)
	stage, err := c.EnsureClient(t.Context(), base, token, prepared)
	require.NoError(t, err)
	require.True(t, stage.Matches && !stage.Enabled)
	active, err := c.EnsureClient(t.Context(), base, token, want)
	require.ErrorIs(t, err, pending)
	require.False(t, active.Matches)
	want.ForceApply = true
	active, err = c.EnsureClient(t.Context(), base, token, want)
	require.NoError(t, err)
	require.True(t, active.Matches && active.Enabled)
	stopped, err := c.EnsureClient(t.Context(), base, token, paused)
	require.ErrorIs(t, err, pending)
	require.False(t, stopped.Matches)
	for _, reply := range []string{
		`{"success":true,"obj":{"nodePending":true}}`,
		`{"success":true,"obj":{"nodePending":true,"nodeResults":[{"nodeId":2,"status":"pending","reason":"timeout"}]}}`,
		`{"success":true,"obj":{"nodePending":true,"nodeResults":[{"nodeId":2,"status":"pending","reason":"deferred"},{"nodeId":3,"status":"failed"}]}}`,
		`{"success":true,"obj":{"nodePending":true,"nodeResults":[{"nodeId":2,"status":"pending","reason":"deferred"},{"nodeId":2,"status":"applied"}]}}`,
		`{"success":false,"obj":{"nodePending":true,"nodeResults":[{"nodeId":2,"status":"pending","reason":"deferred"}]}}`,
	} {
		require.False(t, acknowledged([]byte(reply), true))
	}
}

func TestRefuseClientDrift(t *testing.T) {
	want := testTarget()
	for _, tc := range []struct {
		key   string
		value any
	}{
		{"uuid", "other"}, {"email", "other"}, {"subId", "other"},
		{"inboundIds", []int{3, 7, 9}}, {"inboundIds", []int{7, 7}}, {"inboundIds", nil},
		{"totalGB", want.Quota + 1}, {"expiryTime", want.ExpiryMS + 1},
		{"expiryTime", nil}, {"enable", nil}, {"totalGB", 0},
		{"client", nil},
	} {
		c := clientFixture(t, detailWith(want, tc.key, tc.value))
		_, err := c.EnsureClient(t.Context(), base, token, want)
		require.EqualError(t, err, "invalid", tc.key)
	}
	for _, reply := range []string{
		`{"success":true,"obj":null}`,
		`{"success":false,"msg":"access denied"}`,
		`{"success":false,"msg":"bad response: record not found in inbound"}`,
		`{"msg":"record not found"}`,
		"invalid",
	} {
		c := clientFixture(t, exchange{route: "get/" + want.Email, reply: reply})
		_, err := c.EnsureClient(t.Context(), base, token, want)
		require.EqualError(t, err, "invalid")
	}
}

func TestUnreadableUsageIsNotZero(t *testing.T) {
	want := testTarget()
	noStats := exchange{route: "traffic/" + want.Email, reply: `{"success":true,"obj":null}`}
	c := clientFixture(t, detailWith(want, "usedTraffic", 0), noStats, detailWith(want, "usedTraffic", 0), traffic(want, 0, 0))
	got, err := c.InspectClient(t.Context(), base, token, want)
	require.NoError(t, err)
	require.True(t, got.Matches)
	require.False(t, got.UsageKnown)
	got, err = c.InspectClient(t.Context(), base, token, want)
	require.NoError(t, err)
	require.True(t, got.UsageKnown)
}

func TestTrafficMustBelongToClient(t *testing.T) {
	want := testTarget()
	foreign := want
	foreign.UUID = "other"
	for _, sample := range []exchange{
		traffic(foreign, 1, 1),
		traffic(want, -1, 1),
		traffic(want, math.MaxInt64, 1),
		{route: "traffic/" + want.Email, reply: `{"success":true,"obj":{"up":1,"down":1}}`},
		{route: "traffic/" + want.Email, reply: `{"success":false,"msg":"sensitive"}`},
	} {
		c := clientFixture(t, lookup(want), sample)
		got, err := c.InspectClient(t.Context(), base, token, want)
		require.EqualError(t, err, "invalid")
		require.False(t, got.UsageKnown)
	}
}

func TestClientWriteReadbackIsRequired(t *testing.T) {
	want := testTarget()
	current := want
	current.Enabled = false
	for _, reply := range []exchange{
		lookup(current),
		{route: "get/" + want.Email, reply: absentReply},
		{route: "get/" + want.Email, reply: token},
	} {
		c := clientFixture(t, lookup(current), update(want), reply)
		got, err := c.EnsureClient(t.Context(), base, token, want)
		require.EqualError(t, err, "pending")
		require.False(t, got.Matches)
	}
}

func TestClientWritesRejectRedirects(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	want := testTarget()
	current := want
	current.Enabled = false
	var calls atomic.Int32
	c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1, 3:
			if r.Method != http.MethodGet || !strings.HasSuffix(r.URL.Path, "/get/"+want.Email) {
				t.Error("expected readback")
			}
			fmt.Fprint(w, lookup(current).reply)
		case 2:
			if r.Method != http.MethodPost {
				t.Error("expected write")
			}
			w.Header().Set("Location", "/other")
			w.WriteHeader(http.StatusTemporaryRedirect)
		default:
			t.Error("unexpected followup")
		}
	})
	got, err := c.EnsureClient(t.Context(), base, token, want)
	require.EqualError(t, err, "pending")
	require.False(t, got.Matches)
	require.EqualValues(t, 3, calls.Load())
}

func TestTargetValidationBeforeDNS(t *testing.T) {
	c := clientFixture(t)
	for _, edit := range []func(*ClientTarget){
		func(w *ClientTarget) { w.Email += "/other" },
		func(w *ClientTarget) { w.Email = strings.TrimPrefix(w.Email, "sk-") },
		func(w *ClientTarget) { w.UUID = "00000000-0000-0000-0000-000000000000" },
		func(w *ClientTarget) { w.SubID = "short" },
		func(w *ClientTarget) { w.InboundIDs = nil },
		func(w *ClientTarget) { w.InboundIDs = []int{3, 3} },
		func(w *ClientTarget) { w.InboundIDs = []int{-1} },
		func(w *ClientTarget) { w.ExpiryMS = 0 },
		func(w *ClientTarget) { w.Quota = 0 },
		func(w *ClientTarget) { w.PreviousQuota = -1 },
		func(w *ClientTarget) { w.PreviousQuota = w.Quota },
		func(w *ClientTarget) { w.UpdateDisabled, w.ExistingOnly = true, true },
		func(w *ClientTarget) { w.UpdateDisabled, w.Enabled = true, false },
		func(w *ClientTarget) {
			w.ExistingOnly, w.Enabled, w.ExpiryMS, w.PreviousQuota = true, false, 0, w.Quota
		},
	} {
		w := testTarget()
		edit(&w)
		_, err := c.EnsureClient(t.Context(), base, token, w)
		require.EqualError(t, err, "invalid")
		_, err = c.InspectClient(t.Context(), base, token, w)
		require.EqualError(t, err, "invalid")
	}
}
