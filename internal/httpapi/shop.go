// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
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

func orderDTO(o store.Order) contract.Order {
	return contract.Order{ID: o.ID, Kind: o.Kind, Status: commerce.OrderStatus(o, time.Now()), PlanName: o.PlanName, AmountMinor: decimal(o.AmountMinor), Currency: o.Currency, CreatedAt: date(o.CreatedAt.Time), PayBefore: date(o.PayBefore.Time), SubscriptionID: o.SubscriptionID.String, Lines: publicLines(o.LineSnapshot)}
}
func subDTO(s store.Subscription) contract.Subscription {
	return contract.Subscription{ID: s.ID, PlanID: s.PlanID, PlanName: s.PlanName, Status: commerce.SubscriptionStatus(s, time.Now()), TotalBytes: decimal(s.QuotaBytes), UsedBytes: decimal(s.UsedBytes), ExpiresAt: date(s.ExpiresAt.Time), UpdatedAt: date(s.UpdatedAt.Time), Version: int(s.Version), HasLink: len(s.LinkHash) > 0, Lines: publicLines(s.LineSnapshot)}
}
func (a *API) ListPlans(w http.ResponseWriter, r *http.Request) {
	plans, e := a.catalog(r.Context(), false)
	out := make([]contract.Plan, 0, len(plans))
	for _, p := range plans {
		out = append(out, contract.Plan{ID: p.ID, Revision: p.Revision, Name: p.Name, Days: p.Days, Currency: p.Currency,
			PriceMinor: p.PriceMinor, QuotaBytes: p.QuotaBytes, TopupMinor: p.TopupMinor, TopupBytes: p.TopupBytes, Lines: p.Lines})
	}
	respond(w, out, e)
}
func (a *API) listOrders(w http.ResponseWriter, r *http.Request, admin bool) {
	u := viewer(r)
	records, e := a.q.ListOrders(r.Context(), store.ListOrdersParams{OwnerID: u.ID, IsAdmin: admin && u.Role == "admin"})
	out := make([]contract.Order, 0, len(records))
	for _, o := range records {
		out = append(out, orderDTO(o))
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
	var body contract.Purchase
	if !readJSON(w, r, &body) {
		return
	}
	in := commerce.Purchase{Owner: viewer(r).ID, Plan: body.PlanID, Kind: body.Kind, Request: body.RequestID}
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
	respond(w, orderDTO(o), e)
}
func (a *API) GetOrder(w http.ResponseWriter, r *http.Request, id string) {
	o, e := a.q.OwnedOrder(r.Context(), store.OwnedOrderParams{ID: id, OwnerID: viewer(r).ID})
	respond(w, orderDTO(o), e)
}
func (a *API) PayOrder(w http.ResponseWriter, r *http.Request, id string) {
	o, e := a.orders.Pay(r.Context(), id, viewer(r).ID)
	respond(w, orderDTO(o), e)
}
func (a *API) CancelOrder(w http.ResponseWriter, r *http.Request, id string) {
	o, e := a.orders.Cancel(r.Context(), id, viewer(r).ID)
	respond(w, orderDTO(o), e)
}
func (a *API) receipt(w http.ResponseWriter, r *http.Request) {
	raw, e := io.ReadAll(r.Body)
	if e != nil {
		fail(w, commerce.ErrInvalid)
		return
	}
	_, e = a.orders.Receive(r.Context(), raw, r.Header.Get("X-Demo-Signature"))
	respond(w, contract.Message{Message: "accepted"}, e)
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
func (a *API) RetryOrder(w http.ResponseWriter, r *http.Request, id string) {
	why := reason(w, r)
	if why == "" {
		return
	}
	o, e := a.orders.Retry(r.Context(), viewer(r).ID, id, why)
	respond(w, orderDTO(o), e)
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

func (a *API) IssueLink(w http.ResponseWriter, r *http.Request, id string) {
	var body contract.LinkRequest
	if !readJSON(w, r, &body) {
		return
	}
	uid := viewer(r).ID
	if e := a.auth.CheckPassword(r.Context(), uid, body.Password); e != nil {
		fail(w, e)
		return
	}
	path, e := a.orders.Issue(r.Context(), uid, id)
	respond(w, contract.DownloadLink{URL: path}, e)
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

func (a *API) download(w http.ResponseWriter, r *http.Request) {
	sub, e := a.orders.Download(r.Context(), chi.URLParam(r, "token"))
	if e != nil {
		fail(w, e)
		return
	}
	items, err := lines.Decode(sub.LineSnapshot)
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="subkite-demo.yaml"`)
	w.Header().Set("Subscription-Userinfo", fmt.Sprintf("upload=0; download=%d; total=%d; expire=%d", sub.UsedBytes, sub.QuotaBytes, sub.ExpiresAt.Time.Unix()))
	_, _ = io.WriteString(w, demoProfile(items))
}
