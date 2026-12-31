// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"database/sql"
	"errors"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
)

const reviewPageSize = 20

const reviewQuery = `SELECT r.id,r.order_id,o.plan_name,r.code,r.state,o.amount_minor,e.amount_minor,
   o.currency,e.currency,r.created_at,r.updated_at,r.revision,o.legacy_payment,
   p.provider,p.sandbox FROM payment_reviews r LEFT JOIN payment_sources p ON p.order_id=r.order_id
   JOIN orders o ON o.id=r.order_id JOIN payment_events e
   ON e.transaction_id=r.transaction_id AND e.order_id=r.order_id AND e.result='review'`

var currencyCode = regexp.MustCompile("^[A-Z]{3}$")

// A malformed channel currency must not become arbitrary text in an admin
// response. The original receipt stays in the database for reconciliation.
func reviewCurrency(code string) string {
	if !currencyCode.MatchString(code) {
		return "OTHER"
	}
	return code
}

type reviewScanner interface{ Scan(...any) error }

func scanReview(row reviewScanner, pending *int) (contract.PaymentReview, error) {
	var id, price, received, revision sql.NullInt64
	var order, plan, code, state, expectedCCY, receivedCCY sql.NullString
	var created, updated sql.NullTime
	var legacy, sandbox sql.NullBool
	var provider sql.NullString
	dest := []any{&id, &order, &plan, &code, &state, &price, &received, &expectedCCY, &receivedCCY, &created, &updated, &revision, &legacy, &provider, &sandbox}
	if pending != nil {
		dest = append(dest, pending)
	}
	if err := row.Scan(dest...); err != nil {
		return contract.PaymentReview{}, err
	}
	if !id.Valid {
		return contract.PaymentReview{}, nil
	}
	item := contract.PaymentReview{
		ID: decimal(id.Int64), OrderID: order.String, PlanName: plan.String, Code: code.String,
		State: state.String, ExpectedMinor: decimal(price.Int64), ReceivedMinor: decimal(received.Int64),
		ExpectedCurrency: reviewCurrency(expectedCCY.String), ReceivedCurrency: reviewCurrency(receivedCCY.String),
		CreatedAt: date(created.Time), UpdatedAt: date(updated.Time), Revision: int(revision.Int64),
	}
	if legacy.Bool {
		item.LegacyPayment = &legacy.Bool
	}
	switch provider.String {
	case "epusdt":
		item.EpusdtLive = new(true)
	case "alipay":
		if sandbox.Bool {
			item.AlipaySandbox = new(true)
		} else {
			item.AlipayLive = new(true)
		}
	case "stripe":
		if sandbox.Bool {
			item.StripeSandbox = new(true)
		} else {
			item.StripeLive = new(true)
		}
	}
	return item, nil
}

func (a *API) AdminPaymentReviews(w http.ResponseWriter, r *http.Request, params contract.AdminPaymentReviewsParams) {
	var args []any
	where := " WHERE TRUE"
	add := func(predicate string, v any) {
		args = append(args, v)
		where += " AND " + predicate + "$" + strconv.Itoa(len(args))
	}
	if params.Before != nil {
		cursor := positiveDecimal(*params.Before, math.MaxInt64)
		if cursor == 0 {
			fail(w, commerce.ErrInvalid)
			return
		}
		add("r.id<", cursor)
	}
	if params.State != nil {
		switch *params.State {
		case "open", "checking", "returned":
			add("r.state=", *params.State)
		default:
			fail(w, commerce.ErrInvalid)
			return
		}
	}
	if params.OrderID != nil {
		id := strings.TrimSpace(*params.OrderID)
		if id == "" || len(id) > 128 || !utf8.ValidString(id) || strings.ContainsRune(id, 0) {
			fail(w, commerce.ErrInvalid)
			return
		}
		add("r.order_id=", id)
	}
	// The list and pending count share a snapshot, even on the last page.
	query := `WITH page AS (` + reviewQuery + where + " ORDER BY r.id DESC LIMIT " + strconv.Itoa(reviewPageSize+1) + `),
  counts AS (SELECT COUNT(*) AS pending FROM payment_reviews WHERE state IN ('open','checking'))
  SELECT p.*,c.pending FROM counts c LEFT JOIN page p ON TRUE ORDER BY p.id DESC`
	rows, err := a.pool.QueryContext(r.Context(), query, args...)
	if err != nil {
		fail(w, err)
		return
	}
	defer rows.Close()
	out := contract.PaymentReviewPage{Items: make([]contract.PaymentReview, 0, reviewPageSize)}
	for rows.Next() {
		item, err := scanReview(rows, &out.PendingCount)
		if err != nil {
			fail(w, err)
			return
		}
		if item.ID == "" {
			continue
		}
		if len(out.Items) == reviewPageSize {
			out.NextBefore = out.Items[len(out.Items)-1].ID
			break
		}
		out.Items = append(out.Items, item)
	}
	respond(w, out, rows.Err())
}

func (a *API) ReviewPayment(w http.ResponseWriter, r *http.Request, id string) {
	var body contract.PaymentReviewInput
	if !readJSON(w, r, &body) {
		return
	}
	why := adminReason(w, body.Reason)
	if why == "" {
		return
	}
	key := positiveDecimal(id, math.MaxInt64)
	if key == 0 {
		fail(w, commerce.ErrInvalid)
		return
	}
	err := a.orders.ReviewPayment(r.Context(), viewer(r).ID, key, body.Revision, body.Action, why)
	if errors.Is(err, commerce.ErrConflict) {
		problem(w, 409, "review_conflict", "核对状态已变化，请刷新后确认")
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	item, err := scanReview(a.pool.QueryRowContext(r.Context(), reviewQuery+" WHERE r.id=$1", key), nil)
	respond(w, item, err)
}
