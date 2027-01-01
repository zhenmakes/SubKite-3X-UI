// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/lines"
	"subkite.local/subscriptions/internal/store"
)

func decimal(n int64) string { return strconv.FormatInt(n, 10) }
func date(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}
func publicLines(snapshot string) []contract.Line {
	items, _ := lines.Decode(snapshot)
	result := make([]contract.Line, 0, len(items))
	for _, v := range items {
		result = append(result, contract.Line{Code: v.Code, Name: v.Name, Status: v.Status})
	}
	return result
}

func orderDTO(o store.Order, provider string, live bool, target string) contract.Order {
	out := contract.Order{ID: o.ID, ReviewPending: int(o.ReviewPending), ReviewReturned: int(o.ReviewReturned), Kind: o.Kind, Status: commerce.OrderStatus(o, time.Now()), PlanName: o.PlanName, AmountMinor: decimal(o.AmountMinor), Currency: o.Currency, CreatedAt: date(o.CreatedAt.Time), PayBefore: date(o.PayBefore.Time), SubscriptionID: o.SubscriptionID.String, Lines: publicLines(o.LineSnapshot)}
	if o.Months > 0 {
		out.Months = new(int(o.Months))
		out.MonthlyQuotaBytes = new(decimal(o.QuotaBytes))
	}
	if o.GrantedAt.Valid {
		out.Gifted = &o.GrantedAt.Valid
	}
	if o.LegacyPayment {
		out.LegacyPayment = &o.LegacyPayment
	}
	if o.XuiDelivery {
		out.XuiDelivery = &o.XuiDelivery
	}
	if o.AutoDelivery {
		out.AutoDelivery = new(true)
	}
	switch provider {
	case "alipay":
		out.AlipayAttempt = new(true)
	case "stripe":
		out.StripeAttempt = new(true)
	case "epusdt":
		out.EpusdtAttempt = new(true)
	}
	if live {
		out.PaymentLive = new(true)
	}
	if target != "" {
		out.TargetLive = new(target == "live")
	}
	return out
}
func (a *API) respondOrder(w http.ResponseWriter, r *http.Request, o store.Order, err error) {
	if err != nil {
		fail(w, err)
		return
	}
	p, err := a.q.OrderPayment(r.Context(), o.ID)
	row := orderDTO(o, p.Provider, p.PaymentLive, p.TargetEnvironment)
	if p.RefundState != "" {
		row.RefundState = &p.RefundState
	}
	respond(w, row, err)
}
func (a *API) ListPlans(w http.ResponseWriter, r *http.Request) {
	plans, e := a.catalog(r.Context(), false)
	out := make([]contract.Plan, 0, len(plans))
	for _, p := range plans {
		out = append(out, contract.Plan{ID: p.ID, Revision: p.Revision, Name: p.Name, Days: p.Days, Currency: p.Currency, AutoDelivery: p.AutoDelivery,
			PriceMinor: p.PriceMinor, Periods: p.Periods, QuotaBytes: p.QuotaBytes, TopupMinor: p.TopupMinor, TopupBytes: p.TopupBytes, Lines: p.Lines})
	}
	respond(w, out, e)
}

func adminPaymentCheck(record store.ListOrdersRow) *contract.PaymentCheck {
	o := record.Order
	state := contract.PaymentCheckState(record.CheckState)
	if !state.Valid() || o.PaidAt.Valid || o.GrantedAt.Valid || o.LegacyPayment ||
		o.ReviewPending != 0 || o.ReviewReturned != 0 || o.SubscriptionID.Valid {
		return nil
	}
	check := &contract.PaymentCheck{State: state, Attempts: int(record.CheckAttempts)}
	if record.CheckLastAt > 0 {
		check.LastAt = new(date(time.Unix(record.CheckLastAt, 0)))
	}
	// During a query, next_at holds a worker lease, not a scheduled check.
	if record.CheckNextAt > 0 && state != contract.CheckRunning {
		check.NextAt = new(date(time.Unix(record.CheckNextAt, 0)))
	}
	return check
}

func (a *API) listOrders(w http.ResponseWriter, r *http.Request, admin bool) {
	u := viewer(r)
	records, e := a.q.ListOrders(r.Context(), store.ListOrdersParams{OwnerID: u.ID, IsAdmin: admin && u.Role == "admin"})
	out := make([]contract.Order, 0, len(records))
	var option func(store.Order) string
	if admin && u.Role == "admin" && a.orders != nil {
		option = a.orders.TestPanelOption(r.Context())
	}
	for _, record := range records {
		o := record.Order
		row := orderDTO(o, record.Provider, record.PaymentLive, record.TargetEnvironment)
		if record.RefundState != "" {
			row.RefundState = &record.RefundState
		}
		if admin && u.Role == "admin" {
			row.OwnerID = &o.OwnerID
			row.PaymentCheck = adminPaymentCheck(record)
			if row.Status == "pending" && o.Kind != "purchase" {
				row.SubscriptionID = o.TargetID
			}
		}
		if option != nil && !o.AutoDelivery && row.Status == "pending" {
			if name := option(o); name != "" {
				row.XuiTestPanel = &name
			}
		}
		out = append(out, row)
	}
	respond(w, out, e)
}
func (a *API) ListOrders(w http.ResponseWriter, r *http.Request)  { a.listOrders(w, r, false) }
func (a *API) AdminOrders(w http.ResponseWriter, r *http.Request) { a.listOrders(w, r, true) }
func (a *API) listSubs(w http.ResponseWriter, r *http.Request, admin bool) {
	u := viewer(r)
	records, e := a.q.ListSubscriptions(r.Context(), store.ListSubscriptionsParams{OwnerID: u.ID, IsAdmin: admin && u.Role == "admin"})
	out := make([]contract.Subscription, 0, len(records))
	for _, s := range records {
		out = append(out, subDTO(s))
	}
	respond(w, out, e)
}
func (a *API) ListSubscriptions(w http.ResponseWriter, r *http.Request)  { a.listSubs(w, r, false) }
func (a *API) AdminSubscriptions(w http.ResponseWriter, r *http.Request) { a.listSubs(w, r, true) }
func (a *API) CreateOrder(w http.ResponseWriter, r *http.Request) {
	var body struct {
		contract.Purchase
		Months requestField[int] `json:"months"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	in := commerce.Purchase{Owner: viewer(r).ID, Plan: body.PlanID, Kind: body.Kind, Request: body.RequestID}
	if months := body.Months.value; months != nil {
		if *months < 1 {
			fail(w, commerce.ErrInvalid)
			return
		}
		in.Months = *months
	}
	if body.PlanRevision != nil {
		in.Revision = *body.PlanRevision
		if in.Revision == "" {
			fail(w, commerce.ErrInvalid)
			return
		}
	}
	if body.SubscriptionID != nil {
		in.Target = *body.SubscriptionID
	}
	o, e := a.orders.Create(r.Context(), in)
	if in.Kind == "purchase" && errors.Is(e, commerce.ErrDisabled) {
		problem(w, 409, "auto_delivery_unavailable", "该套餐暂时无法交付，请刷新后选择其他套餐")
		return
	}
	a.respondOrder(w, r, o, e)
}
func (a *API) GetOrder(w http.ResponseWriter, r *http.Request, id string) {
	o, e := a.q.OwnedOrder(r.Context(), store.OwnedOrderParams{ID: id, OwnerID: viewer(r).ID})
	a.respondOrder(w, r, o, e)
}
func (a *API) CancelOrder(w http.ResponseWriter, r *http.Request, id string) {
	o, e := a.orders.Cancel(r.Context(), id, viewer(r).ID)
	a.respondOrder(w, r, o, e)
}
func reason(w http.ResponseWriter, r *http.Request) string {
	var body contract.Reason
	if !readJSON(w, r, &body) {
		return ""
	}
	s := strings.TrimSpace(body.Reason)
	if s == "" || utf8.RuneCountInString(s) > 300 {
		problem(w, 400, "reason", "请填写 1 至 300 字的操作原因")
		return ""
	}
	return s
}
func (a *API) GrantOrder(w http.ResponseWriter, r *http.Request, id string) {
	var body contract.GrantInput
	if !readJSON(w, r, &body) {
		return
	}
	if body.XuiDelivery == nil {
		fail(w, commerce.ErrInvalid)
		return
	}
	why := adminReason(w, body.Reason)
	if why == "" {
		return
	}
	if a.orders == nil {
		fail(w, commerce.ErrDisabled)
		return
	}
	o, err := a.orders.Grant(r.Context(), viewer(r).ID, id, why, *body.XuiDelivery)
	a.respondOrder(w, r, o, err)
}

func (a *API) RetryOrder(w http.ResponseWriter, r *http.Request, id string) {
	why := reason(w, r)
	if why == "" {
		return
	}
	o, e := a.orders.Retry(r.Context(), viewer(r).ID, id, why)
	a.respondOrder(w, r, o, e)
}
func (a *API) setPause(w http.ResponseWriter, r *http.Request, id string, state bool) {
	why := reason(w, r)
	if why == "" {
		return
	}
	sub, e := a.orders.Pause(r.Context(), viewer(r).ID, id, why, state)
	respond(w, subDTO(sub), e)
}
func (a *API) PauseSubscription(w http.ResponseWriter, r *http.Request, id string) {
	a.setPause(w, r, id, true)
}
func (a *API) ResumeSubscription(w http.ResponseWriter, r *http.Request, id string) {
	a.setPause(w, r, id, false)
}

// The offline sample cannot forward traffic. The labels only exercise the
// selector and downloading workflow. It contains no upstream or customer data.
func demoProfile(items []lines.Item) string {
	labels := make([]string, len(items))
	for i, item := range items {
		labels[i] = strconv.Quote(item.Name + " · 模拟")
	}
	var b strings.Builder
	b.WriteString(`# SubKite local demo only. No network proxy is provided.
# 仅供本地订阅流程验收，所有标签均为直连。
mode: rule
proxies: []
proxy-groups:
  - { name: PROXY, type: select, proxies: [`)
	b.WriteString(strings.Join(labels, ", "))
	b.WriteString(", DIRECT] }\n")
	for _, label := range labels {
		fmt.Fprintf(&b, "  - { name: %s, type: select, proxies: [DIRECT] }\n", label)
	}
	b.WriteString("rules:\n  - MATCH,PROXY\n")
	return b.String()
}

func subscriptionUserinfo(sub store.Subscription) string {
	used, total := currentUsage(sub)
	return fmt.Sprintf("upload=0; download=%d; total=%d; expire=%d", used, total, sub.ExpiresAt.Time.Unix())
}

func (a *API) download(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	sub, e := a.orders.Download(r.Context(), token)
	if e != nil {
		fail(w, e)
		return
	}
	if sub.XuiDelivery {
		format := r.URL.Query().Get("format")
		payload, err := a.orders.TestProfile(r.Context(), token, sub, format)
		if err != nil {
			fail(w, err)
			return
		}
		if format == "base64" {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Content-Disposition", `attachment; filename="subkite.txt"`)
		} else {
			w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
			w.Header().Set("Content-Disposition", `attachment; filename="subkite.yaml"`)
		}
		w.Header().Set("Subscription-Userinfo", subscriptionUserinfo(sub))
		_, _ = w.Write(payload)
		return
	}
	items, err := lines.Decode(sub.LineSnapshot)
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="subkite-demo.yaml"`)
	w.Header().Set("Subscription-Userinfo", subscriptionUserinfo(sub))
	_, _ = io.WriteString(w, demoProfile(items))
}
