// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package xui

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

// ClientTarget describes a single dedicated VLESS identity with a shared byte
// quota. UUID and SubID are credentials and must never be logged.
type ClientTarget struct {
	Email, UUID, SubID string
	InboundIDs         []int
	Quota, ExpiryMS    int64
	Enabled            bool
	ForceApply         bool  // retry a write with an unconfirmed node result
	ExistingOnly       bool  // never create an identity or restore missing attachments
	PreviousQuota      int64 // cycle rollover: accept only this or the target quota at identical expiry
	UpdateDisabled     bool  // apply a renewal or top-up without enabling an exhausted client
}

// ClientState intentionally excludes all identity and credential fields.
type ClientState struct {
	Exists, Matches      bool
	Enabled, UsageKnown  bool
	Uploaded, Downloaded int64
	InboundIDs           []int
}

var (
	clientEmail = regexp.MustCompile(`^sk-[0-9a-f]{32}$`)
	clientUUID  = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	clientSubID = regexp.MustCompile(`^[0-9a-f]{16}$`)
)

func validIDs(ids []int) bool {
	if len(ids) > 16 {
		return false
	}
	for i, id := range ids {
		if id < 1 || id > math.MaxInt32 || slices.Contains(ids[:i], id) {
			return false
		}
	}
	return true
}

func (want ClientTarget) valid() bool {
	if want.PreviousQuota < 0 || (want.UpdateDisabled && want.Enabled) {
		return false
	}
	if (want.PreviousQuota > 0 || want.UpdateDisabled) && (!want.ExistingOnly || want.ExpiryMS <= 0) {
		return false
	}
	return clientEmail.MatchString(want.Email) && clientUUID.MatchString(want.UUID) &&
		clientSubID.MatchString(want.SubID) && want.Quota > 0 && want.ExpiryMS >= 0 &&
		(!want.Enabled || want.ExpiryMS > 0) && len(want.InboundIDs) > 0 && validIDs(want.InboundIDs)
}

func (want ClientTarget) pauseOnly() bool {
	return !want.Enabled && want.ExpiryMS > 0 && want.PreviousQuota == 0 && !want.UpdateDisabled
}

// The read model identifies the credential by "uuid". On creation the same
// value is called "id", while the numeric record ID is assigned by the panel.
type clientRecord struct {
	Email      string `json:"email"`
	UUID       string `json:"uuid"`
	SubID      string `json:"subId"`
	Enable     *bool  `json:"enable"`
	TotalGB    int64  `json:"totalGB"`
	ExpiryTime *int64 `json:"expiryTime"`
}

// GET /clients/get/:email returns a ClientDetailPayload, unlike the flat
// /clients/list rows. The membership list is a sibling of the client record.
type clientDetail struct {
	Client      *clientRecord `json:"client"`
	InboundIDs  []int         `json:"inboundIds"`
	UsedTraffic *int64        `json:"usedTraffic"`
}

type observed struct {
	ClientState
	quota, expiry int64
	used          int64
}

func (p *panel) inspect(ctx context.Context, want ClientTarget) (observed, error) {
	data, err := p.get(ctx, "clients/get/"+want.Email, maxBody)
	if err != nil {
		return observed{}, err
	}
	var reply struct {
		Success *bool         `json:"success"`
		Msg     string        `json:"msg"`
		Obj     *clientDetail `json:"obj"`
	}
	if json.Unmarshal(data, &reply) != nil || reply.Success == nil {
		return observed{}, invalid
	}
	// v3.13 returns HTTP 200 with a localized prefix and the original GORM
	// not-found error. No other upstream failure authorizes a create.
	if !*reply.Success {
		if reply.Obj == nil && (reply.Msg == "record not found" || strings.HasSuffix(reply.Msg, " (record not found)")) {
			return observed{}, nil
		}
		return observed{}, invalid
	}
	detail := reply.Obj
	if detail == nil || detail.Client == nil || detail.InboundIDs == nil || !validIDs(detail.InboundIDs) {
		return observed{}, invalid
	}
	record := detail.Client
	if record.Email != want.Email || record.UUID != want.UUID || record.SubID != want.SubID ||
		record.Enable == nil || record.TotalGB < 1 || record.ExpiryTime == nil || *record.ExpiryTime < 0 {
		return observed{}, invalid
	}
	for _, id := range detail.InboundIDs {
		if !slices.Contains(want.InboundIDs, id) {
			return observed{}, invalid
		}
	}
	got := observed{quota: record.TotalGB, expiry: *record.ExpiryTime}
	got.Exists, got.Enabled, got.InboundIDs = true, *record.Enable, detail.InboundIDs
	got.Matches = got.Enabled == want.Enabled && got.quota == want.Quota && got.expiry == want.ExpiryMS &&
		len(detail.InboundIDs) == len(want.InboundIDs)
	if detail.UsedTraffic != nil {
		got.used = *detail.UsedTraffic
	}
	return got, nil
}

// InspectClient reads one aggregate traffic record. Detail's usedTraffic
// defaults to zero on missing statistics, so it cannot establish a reading.
func (c Client) InspectClient(ctx context.Context, base, token string, want ClientTarget) (ClientState, error) {
	if !want.valid() {
		return ClientState{}, invalid
	}
	p, err := c.panel(base, token)
	if err != nil {
		return ClientState{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	got, err := p.inspect(ctx, want)
	if err != nil || !got.Exists {
		return got.ClientState, err
	}
	// A live identity that needs suspension takes priority over metering.
	// Once disabled, subsequent samples can still reconcile its usage.
	if want.pauseOnly() && got.Enabled {
		return got.ClientState, nil
	}
	data, err := p.get(ctx, "clients/traffic/"+want.Email, maxBody)
	if err != nil {
		// Do not let unavailable counters prevent an explicit suspension.
		if want.pauseOnly() {
			return got.ClientState, nil
		}
		return ClientState{}, err
	}
	var reply struct {
		Success bool `json:"success"`
		Obj     *struct {
			Email string `json:"email"`
			UUID  string `json:"uuid"`
			SubID string `json:"subId"`
			Up    *int64 `json:"up"`
			Down  *int64 `json:"down"`
		} `json:"obj"`
	}
	if json.Unmarshal(data, &reply) != nil || !reply.Success {
		return ClientState{}, invalid
	}
	traffic := reply.Obj
	if traffic == nil {
		return got.ClientState, nil
	}
	if traffic.Email != want.Email || traffic.UUID != want.UUID || traffic.SubID != want.SubID ||
		traffic.Up == nil || traffic.Down == nil || *traffic.Up < 0 || *traffic.Down < 0 || *traffic.Up > math.MaxInt64-*traffic.Down {
		return ClientState{}, invalid
	}
	got.Uploaded, got.Downloaded, got.UsageKnown = *traffic.Up, *traffic.Down, true
	return got.ClientState, nil
}

const pending failure = "pending"

// A panel can commit only part of a create or update. Even a successful
// response may leave a remote node awaiting reconciliation.
func acknowledged(data []byte, preparing bool) bool {
	var reply struct {
		Success bool `json:"success"`
		Obj     *struct {
			Pending bool `json:"nodePending"`
			Results []struct {
				NodeID int    `json:"nodeId"`
				Status string `json:"status"`
				Reason string `json:"reason"`
			} `json:"nodeResults"`
		} `json:"obj"`
	}
	if json.Unmarshal(data, &reply) != nil || !reply.Success {
		return false
	}
	if reply.Obj != nil {
		deferred := false
		seen := make(map[int]bool, len(reply.Obj.Results))
		for _, row := range reply.Obj.Results {
			if row.NodeID <= 0 || seen[row.NodeID] {
				return false
			}
			seen[row.NodeID] = true
			// v3.13 deliberately skips pushing a new disabled identity.
			// This only confirms staging on the panel, never activation.
			if preparing && row.Status == "pending" && row.Reason == "deferred" {
				deferred = true
				continue
			}
			if row.Status != "applied" {
				return false
			}
		}
		return reply.Obj.Pending == deferred
	}
	return true
}

func (p *panel) writeAndRead(ctx context.Context, want ClientTarget, endpoint string, body any) (observed, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return observed{}, invalid
	}
	data, err := p.request(ctx, http.MethodPost, "clients/"+endpoint, maxBody, raw)
	if err == denied || err == blocked || err == tlsFailure {
		return observed{}, err
	}
	got, readErr := p.inspect(ctx, want)
	preparing := !want.Enabled && want.ExpiryMS == 0 && got.Matches && (endpoint == "add" || endpoint == want.Email+"/attach")
	if err != nil || !acknowledged(data, preparing) || readErr != nil {
		got.Matches = false
		return got, pending
	}
	return got, nil
}

// A rollover can reduce a quota, but cannot change the term or overwrite
// an unrelated grant. Accept the exact target again after a lost response.
func (got observed) canApply(want ClientTarget) bool {
	if !got.Exists || (got.expiry == 0 && (got.Enabled || want.UpdateDisabled)) {
		return false
	}
	if want.PreviousQuota > 0 {
		return got.expiry == want.ExpiryMS && (got.quota == want.PreviousQuota || got.quota == want.Quota)
	}
	return got.quota <= want.Quota && got.expiry <= want.ExpiryMS
}

// EnsureClient never detaches inbounds, replaces identity, or resets counters.
// The caller serializes operations per subscription and persists pending writes.
func (c Client) EnsureClient(ctx context.Context, base, token string, want ClientTarget) (ClientState, error) {
	if !want.valid() {
		return ClientState{}, invalid
	}
	p, err := c.panel(base, token)
	if err != nil {
		return ClientState{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	got, err := p.inspect(ctx, want)
	if err != nil {
		return ClientState{}, err
	}
	pause := want.pauseOnly()
	fields := map[string]any{"enable": want.Enabled, "totalGB": want.Quota, "expiryTime": want.ExpiryMS}
	if !got.Exists {
		if pause {
			return got.ClientState, nil
		}
		if want.ExistingOnly {
			return got.ClientState, invalid
		}
		fields["email"], fields["id"], fields["subId"] = want.Email, want.UUID, want.SubID
		got, err = p.writeAndRead(ctx, want, "add", map[string]any{"client": fields, "inboundIds": want.InboundIDs})
		if err == nil && !got.Matches {
			err = pending
		}
		return got.ClientState, err
	}
	if !got.canApply(want) {
		return got.ClientState, invalid
	}
	if !pause && len(got.InboundIDs) < len(want.InboundIDs) {
		if want.ExistingOnly {
			return got.ClientState, invalid
		}
		var missing []int
		for _, id := range want.InboundIDs {
			if !slices.Contains(got.InboundIDs, id) {
				missing = append(missing, id)
			}
		}
		got, err = p.writeAndRead(ctx, want, want.Email+"/attach", map[string]any{"inboundIds": missing})
		if err != nil {
			return got.ClientState, err
		}
		if !got.canApply(want) || len(got.InboundIDs) != len(want.InboundIDs) {
			return got.ClientState, pending
		}
		// Attaching the missing subset already confirmed preparation.
		// Sending a redundant update can turn deferred staging into a failure.
		if !want.Enabled && want.ExpiryMS == 0 && got.Matches {
			return got.ClientState, nil
		}
	}
	if !want.ForceApply && (got.Matches || (pause && !got.Enabled)) {
		return got.ClientState, nil
	}
	// Omitted fields keep their values on 3X-UI v3.13, including the
	// per-inbound flow. A pause only changes the enable flag.
	if pause {
		fields = map[string]any{"enable": false}
	}
	got, err = p.writeAndRead(ctx, want, "update/"+want.Email, fields)
	if err == nil && (!got.Exists || (pause && got.Enabled) || (!pause && !got.Matches)) {
		err = pending
	}
	return got.ClientState, err
}
