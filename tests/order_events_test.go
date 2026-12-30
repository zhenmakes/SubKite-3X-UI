// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"crypto/rand"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/testdb"
)

// Keep this projection independent of the generated model. An accidental
// expansion to include audit IDs, actors or details should fail the test.
type orderEventsPayload struct {
	Items []struct {
		Kind      string `json:"kind"`
		CreatedAt string `json:"createdAt"`
	} `json:"items"`
	NextBefore *string `json:"nextBefore"`
}

func orderEvents(t *testing.T, f shopFixture, id, query string, hidden ...string) ([]string, string) {
	t.Helper()
	suffix := id + "/events" + query
	user := f.owner.request(t, "GET", "/api/orders/"+suffix, nil, 200)
	admin := f.admin.request(t, "GET", "/api/admin/orders/"+suffix, nil, 200)
	page := ticketResponse[orderEventsPayload](t, user, hidden...)
	require.Equal(t, page, ticketResponse[orderEventsPayload](t, admin, hidden...))
	require.NotNil(t, page.Items)
	require.NotNil(t, page.NextBefore)
	kinds := make([]string, len(page.Items))
	for i, item := range page.Items {
		_, err := time.Parse(time.RFC3339Nano, item.CreatedAt)
		require.NoError(t, err)
		kinds[i] = item.Kind
	}
	return kinds, *page.NextBefore
}

func TestOrderEventsAccess(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		order := f.purchase(t)
		own := "/api/orders/" + order.ID + "/events"
		staff := "/api/admin/orders/" + order.ID + "/events"
		other := newBrowser(t, f.owner.origin)
		creds := register(t, other)
		id := fetch[contract.User](t, other, "GET", "/api/me", nil).ID
		other.request(t, "GET", own, nil, 404)
		f.admin.request(t, "POST", "/api/admin/users/"+id+"/support", supportChange(true, 1, "客服排班"), 200)
		support := supportLogin(t, f.admin.origin, creds, id, "support")
		f.guest.request(t, "GET", own, nil, 401)
		newBrowser(t, f.admin.origin).request(t, "GET", staff, nil, 401)
		f.owner.request(t, "GET", staff, nil, 404)
		support.request(t, "GET", staff, nil, 403)
		support.request(t, "GET", own, nil, 404)
		f.admin.request(t, "GET", own, nil, 404)
		missing := uuid.NewString() + "/events"
		f.owner.request(t, "GET", "/api/orders/"+missing, nil, 404)
		f.admin.request(t, "GET", "/api/admin/orders/"+missing, nil, 404)
		for _, value := range []string{"", "0", "-1", "abc", "9223372036854775808"} {
			f.owner.request(t, "GET", own+"?before="+value, nil, 400)
			f.admin.request(t, "GET", staff+"?before="+value, nil, 400)
		}
	})
}

func TestOrderEventsPaymentAndCancellation(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		pending := f.purchase(t)
		first := testReceipt(t, pending)
		f.send(t, first)
		f.send(t, first)
		paid := awaitDelivery(t, f.owner, pending)
		events, cursor := orderEvents(t, f, paid.ID, "", paid.ID, paid.SubscriptionID, f.creds.Email, first.Transaction)
		require.Equal(t, []string{"delivery.delivered", "payment.applied", "order.created"}, events)
		require.Empty(t, cursor)

		order := f.purchase(t)
		for range 2 {
			f.owner.request(t, "POST", "/api/orders/"+order.ID+"/cancel", nil, 200)
		}
		events, cursor = orderEvents(t, f, order.ID, "")
		require.Equal(t, []string{"order.cancelled", "order.created"}, events)
		require.Empty(t, cursor)
		receipt := testReceipt(t, order)
		f.send(t, receipt)
		f.send(t, receipt)
		page := fetch[contract.PaymentReviewPage](t, f.admin, "GET", reviewsPath+"?orderId="+order.ID, nil)
		require.Len(t, page.Items, 1)
		path := reviewsPath + "/" + page.Items[0].ID
		reason := "private-" + rand.Text()
		f.admin.request(t, "POST", path, reviewAction("start", 1, reason), 200)
		f.admin.request(t, "POST", path, reviewAction("record_return", 2, reason), 200)
		f.send(t, receipt)
		events, cursor = orderEvents(t, f, order.ID, "", order.ID, receipt.Transaction, reason,
			f.creds.Email, "operator@example.test", sessionToken(t, f.owner), sessionToken(t, f.admin))
		require.Equal(t, []string{"payment.returned", "payment.checking", "payment.review", "order.cancelled", "order.created"}, events)
		require.Empty(t, cursor)
	})
}

func TestOrderEventsPaginationAndProjection(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		f := setupShop(t, pool)
		source := f.purchase(t)
		// A historical order may exist without any audit trail.
		id := uuid.NewString()
		_, err := pool.ExecContext(t.Context(), `INSERT INTO orders
			(id,owner_id,request_id,kind,plan_id,plan_name,amount_minor,currency,days,quota_bytes,line_snapshot)
			SELECT $1,owner_id,$2,kind,plan_id,plan_name,amount_minor,currency,days,quota_bytes,line_snapshot
			FROM orders WHERE id=$3`, id, rand.Text(), source.ID)
		require.NoError(t, err)
		events, cursor := orderEvents(t, f, id, "")
		require.Empty(t, events)
		require.Empty(t, cursor)

		actor := fetch[contract.User](t, f.admin, "GET", "/api/me", nil)
		detail := "private-" + rand.Text()
		insert := func(kind string, when time.Time) string {
			t.Helper()
			var seq int64
			err := pool.QueryRowContext(t.Context(), `INSERT INTO audit_log(actor_id,subject,action,detail,created_at)
				VALUES ($1,$2,$3,$4,$5) RETURNING id`, actor.ID, id, kind, detail, when).Scan(&seq)
			require.NoError(t, err)
			return strconv.FormatInt(seq, 10)
		}
		// Make timestamps run in the opposite direction from audit IDs.
		base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		var ids, want []string
		for i := range 31 {
			kind := []string{"delivery.partial", "delivery.retry", "delivery.failed"}[i%3]
			ids = append(ids, insert(kind, base.Add(-time.Duration(i)*time.Minute)))
			want = append([]string{kind}, want...)
		}
		insert("delivery.internal", base)
		insert("user.disabled", base)
		events, cursor = orderEvents(t, f, id, "", actor.ID, actor.Email, detail)
		require.Equal(t, want[:30], events)
		require.Equal(t, ids[1], cursor)
		// A new event cannot shift the next page or repeat its boundary.
		insert("delivery.delivered", base)
		events, next := orderEvents(t, f, id, "?before="+cursor)
		require.Equal(t, want[30:], events)
		require.Empty(t, next)
		events, next = orderEvents(t, f, id, "?before="+ids[30])
		require.Equal(t, want[1:], events)
		require.Empty(t, next)
	})
}
