// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"time"

	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/store"
)

// Remote counters remain cumulative. API totals and subscription downloads
// share the same current-cycle baseline, including any top-ups this month.
func currentUsage(s store.Subscription) (used, total int64) {
	return s.UsedBytes - s.CycleBaseBytes, s.QuotaBytes - s.CycleBaseBytes
}

func subDTO(s store.Subscription) contract.Subscription {
	now := time.Now().UTC()
	used, total := currentUsage(s)
	out := contract.Subscription{
		ID: s.ID, PlanID: s.PlanID, PlanName: s.PlanName, Status: commerce.SubscriptionStatus(s, now),
		TotalBytes: decimal(total), UsedBytes: decimal(used), ExpiresAt: date(s.ExpiresAt.Time),
		UpdatedAt: date(s.UpdatedAt.Time), Version: int(s.Version), HasLink: len(s.LinkHash) > 0, LinkRevision: decimal(s.LinkRevision), Lines: publicLines(s.LineSnapshot),
		UsageAt: date(s.UsageAt.Time), UsageCheckedAt: date(s.UsageCheckedAt.Time), UsageReview: s.UsageReview,
		UsageStale:    s.UsageAt.Valid && now.Sub(s.UsageAt.Time) > 24*time.Hour,
		UsageCounters: []contract.UsageCounter{},
	}
	if s.MonthlyQuotaBytes > 0 {
		out.MonthlyQuotaBytes = new(decimal(s.MonthlyQuotaBytes))
		if s.NextResetAt.Valid && s.NextResetAt.Time.Before(s.ExpiresAt.Time) {
			out.NextResetAt = new(date(s.NextResetAt.Time))
		}
	}
	if s.AutoDelivery {
		out.AutoDelivery = new(true)
	}
	if s.RefundHold {
		out.RefundHold = new(true)
	}
	if s.XuiDelivery {
		out.XuiDelivery, out.XuiSyncPending = &s.XuiDelivery, &s.XuiSyncPending
	} else if s.UsageAt.Valid {
		var counters []contract.UsageCounter
		if json.Unmarshal([]byte(s.UsageSnapshot), &counters) != nil || len(counters) == 0 || len(counters) != len(out.Lines) {
			out.UsageReview = true
		} else {
			out.UsageCounters = counters
		}
	}
	return out
}

func (a *API) ReportUsage(w http.ResponseWriter, r *http.Request, id string) {
	var body contract.UsageInput
	if !readJSON(w, r, &body) {
		return
	}
	reason := adminReason(w, body.Reason)
	if reason == "" {
		return
	}
	observed, err := time.Parse(time.RFC3339Nano, body.ObservedAt)
	if err != nil || observed.Year() < 1 || body.Version < 1 || body.Version > math.MaxInt32 {
		problem(w, 400, "invalid_usage", "请检查采集时间和订阅版本")
		return
	}
	input := commerce.UsageInput{
		RequestID: body.RequestID, Version: body.Version, ObservedAt: observed, Reason: reason,
		Counters: make([]commerce.Counter, 0, len(body.Counters)),
	}
	for _, c := range body.Counters {
		input.Counters = append(input.Counters, commerce.Counter{Code: c.Code, Bytes: c.Bytes})
	}
	sub, err := a.orders.ReportUsage(r.Context(), viewer(r).ID, id, input)
	switch {
	case errors.Is(err, commerce.ErrInvalid):
		problem(w, 400, "invalid_usage", "请为每条线路填写累计字节数，并检查采集时间")
	case errors.Is(err, commerce.ErrConflict):
		problem(w, 409, "usage_conflict", "已有更新的样本、订阅版本已变化或请求编号被占用，请刷新后核对")
	default:
		respond(w, subDTO(sub), err)
	}
}
