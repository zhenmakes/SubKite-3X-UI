// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tests

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/adapters/demopanel"
	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/testdb"
)

const notificationsPath = "/api/notifications"

func checkAdminInboxEmpty(t *testing.T, pool *db.DB, admin *browser) {
	t.Helper()
	admin.request(t, "GET", notificationsPath+"/unread", nil, 404)
	me := fetch[contract.User](t, admin, "GET", "/api/me", nil)
	var count int
	require.NoError(t, pool.QueryRowContext(t.Context(), "SELECT count(*) FROM notifications WHERE owner_id=$1", me.ID).Scan(&count))
	require.Zero(t, count)
}

func checkUnread(t *testing.T, b *browser, want int) {
	t.Helper()
	got := fetch[contract.UnreadCount](t, b, "GET", notificationsPath+"/unread", nil)
	require.Equal(t, want, got.UnreadCount)
}

func insertNotification(t *testing.T, pool *db.DB, owner string, id int64) string {
	t.Helper()
	_, err := pool.ExecContext(t.Context(), `INSERT INTO notifications(id,owner_id,kind,resource_id,label)
        VALUES ($1,$2,'payment.applied',$3,'测试套餐')`, id, owner, uuid.NewString())
	require.NoError(t, err)
	return strconv.FormatInt(id, 10)
}

func TestNotificationsAccessAndValidation(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		admin := settingsAdmin(t, pool)
		guest := newBrowser(t, userOrigin(t, pool))
		user := newBrowser(t, guest.origin)
		register(t, user)
		me := fetch[contract.User](t, user, "GET", "/api/me", nil)
		id := insertNotification(t, pool, me.ID, 1)
		through := contract.ReadAllInput{ThroughID: id}
		guest.request(t, "GET", notificationsPath, nil, 401)
		guest.request(t, "GET", notificationsPath+"/unread", nil, 401)
		guest.request(t, "POST", notificationsPath+"/"+id+"/read", nil, 401)
		guest.request(t, "POST", notificationsPath+"/read-all", through, 401)

		// Check resource ownership on the customer site separately from route isolation.
		other := newBrowser(t, user.origin)
		register(t, other)
		checkUnread(t, other, 0)
		require.Equal(t, contract.NotificationPage{Items: []contract.Notification{}},
			fetch[contract.NotificationPage](t, other, "GET", notificationsPath, nil))
		other.request(t, "POST", notificationsPath+"/"+id+"/read", nil, 404)
		other.request(t, "POST", notificationsPath+"/read-all", through, 404)
		checkAdminInboxEmpty(t, pool, admin)
		admin.request(t, "POST", notificationsPath+"/"+id+"/read", nil, 404)
		admin.request(t, "POST", notificationsPath+"/read-all", through, 404)
		const missing = "9223372036854775807"
		user.request(t, "POST", notificationsPath+"/"+missing+"/read", nil, 404)
		user.request(t, "POST", notificationsPath+"/read-all", contract.ReadAllInput{ThroughID: missing}, 404)
		for _, invalid := range []string{"0", "01", "-1", "1.5", "abc", "9223372036854775808"} {
			user.request(t, "GET", notificationsPath+"?before="+invalid, nil, 400)
			user.request(t, "POST", notificationsPath+"/"+invalid+"/read", nil, 400)
			user.request(t, "POST", notificationsPath+"/read-all", contract.ReadAllInput{ThroughID: invalid}, 400)
		}
		user.request(t, "GET", notificationsPath+"?unread=invalid", nil, 400)
		for _, body := range []map[string]any{{}, {"throughId": 1}, {"throughId": id, "ownerId": me.ID}} {
			user.request(t, "POST", notificationsPath+"/read-all", body, 400)
		}
		checkUnread(t, user, 1)
	})
}

func TestNotificationsPaginationAndRead(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		settingsAdmin(t, pool)
		user := newBrowser(t, userOrigin(t, pool))
		register(t, user)
		other := newBrowser(t, user.origin)
		register(t, other)
		me := fetch[contract.User](t, user, "GET", "/api/me", nil)
		operator := fetch[contract.User](t, other, "GET", "/api/me", nil)
		// Sparse IDs beyond Number.MAX_SAFE_INTEGER must round-trip exactly.
		const base int64 = 1<<53 + 1
		ids := make([]string, 40)
		for i := range ids {
			ids[i] = insertNotification(t, pool, me.ID, base+2*int64(i))
		}
		foreign := insertNotification(t, pool, operator.ID, base+51)
		user.request(t, "POST", notificationsPath+"/"+foreign+"/read", nil, 404)
		user.request(t, "POST", notificationsPath+"/read-all", contract.ReadAllInput{ThroughID: foreign}, 404)
		checkUnread(t, user, 40)
		page := func(query string) contract.NotificationPage {
			t.Helper()
			return fetch[contract.NotificationPage](t, user, "GET", notificationsPath+query, nil)
		}
		first := page("")
		require.Len(t, first.Items, 20)
		require.Equal(t, 40, first.UnreadCount)
		require.Equal(t, ids[20], first.NextBefore)
		// A new arrival cannot shift the remaining page or be acknowledged by
		// a "read all" request using the latest ID from the original page.
		latest := insertNotification(t, pool, me.ID, base+80)
		second := page("?before=" + first.NextBefore)
		require.Len(t, second.Items, 20)
		require.Empty(t, second.NextBefore)
		require.Equal(t, 41, second.UnreadCount)
		for i, item := range append(first.Items, second.Items...) {
			require.Equal(t, ids[39-i], item.ID)
			require.False(t, item.Read)
		}
		empty := page("?before=" + ids[0])
		require.Equal(t, contract.NotificationPage{Items: []contract.Notification{}, UnreadCount: 41}, empty)

		path := notificationsPath + "/" + ids[30] + "/read"
		result := fetch[contract.Message](t, user, "POST", path, nil)
		require.NotEmpty(t, result.Message)
		checkUnread(t, user, 40)
		// Move the first read into the past so repeated writes are detectable
		// even when the database clock only has second precision.
		original := time.Date(2020, 5, 1, 12, 0, 0, 0, time.UTC)
		_, err := pool.ExecContext(t.Context(), "UPDATE notifications SET read_at=$1 WHERE id=$2 AND read_at IS NOT NULL", original, base+60)
		require.NoError(t, err)
		user.request(t, "POST", path, nil, 200)
		checkUnread(t, user, 40)
		before := "?before=" + ids[31]
		all := page(before)
		require.Len(t, all.Items, 20)
		require.Equal(t, ids[30], all.Items[0].ID)
		require.True(t, all.Items[0].Read)
		unread := page(before + "&unread=true")
		require.Equal(t, 40, unread.UnreadCount)
		require.Len(t, unread.Items, 20)
		for i, item := range unread.Items {
			require.Equal(t, ids[29-i], item.ID)
			require.False(t, item.Read)
		}
		require.Equal(t, ids[10], unread.NextBefore)
		for range 2 {
			result := fetch[contract.Message](t, user, "POST", notificationsPath+"/read-all",
				contract.ReadAllInput{ThroughID: first.Items[0].ID})
			require.NotEmpty(t, result.Message)
			checkUnread(t, user, 1)
		}
		unread = page("?unread=true")
		require.Len(t, unread.Items, 1)
		require.Equal(t, latest, unread.Items[0].ID)
		require.False(t, unread.Items[0].Read)
		require.Empty(t, unread.NextBefore)
		older := page("?before=" + first.NextBefore)
		require.Len(t, older.Items, 20)
		for _, item := range older.Items {
			require.True(t, item.Read)
		}
		var readAt time.Time
		require.NoError(t, pool.QueryRowContext(t.Context(), "SELECT read_at FROM notifications WHERE id=$1", base+60).Scan(&readAt))
		require.True(t, readAt.Equal(original))
		checkUnread(t, other, 1)
		user.request(t, "POST", notificationsPath+"/"+latest+"/read", nil, 200)
		checkUnread(t, user, 0)
		require.Equal(t, contract.NotificationPage{Items: []contract.Notification{}}, page("?unread=true"))
	})
}

func TestNotificationsCheckoutAndPrivacy(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		key, err := pool.AppSecret(ctx)
		require.NoError(t, err)
		orders, err := commerce.New(pool, demopanel.Panel{Pool: pool}, key, true)
		require.NoError(t, err)
		startWorker(t, orders)
		userURL, adminURL := shopOrigins(t, pool, orders, key)
		admin, owner := newBrowser(t, adminURL), newBrowser(t, userURL)
		admin.request(t, "POST", "/api/setup", contract.SetupRequest{
			Email: "operator@example.test", Password: rand.Text(),
		}, 200)
		credentials := register(t, owner)
		pending := fetch[contract.Order](t, owner, "POST", "/api/orders", contract.Purchase{
			PlanID: "duo", Kind: "purchase", RequestID: rand.Text(),
		})
		checkUnread(t, owner, 0)

		// Reject the notification write. The payment must still be retryable.
		_, err = pool.ExecContext(ctx, "ALTER TABLE notifications RENAME TO unavailable_notifications")
		require.NoError(t, err)
		path := "/api/orders/" + pending.ID
		owner.request(t, "POST", path+"/pay", nil, 500)
		_, err = pool.ExecContext(ctx, "ALTER TABLE unavailable_notifications RENAME TO notifications")
		require.NoError(t, err)
		require.Equal(t, "pending", fetch[contract.Order](t, owner, "GET", path, nil).Status)
		require.Empty(t, fetch[[]contract.Subscription](t, owner, "GET", "/api/subscriptions", nil))
		checkUnread(t, owner, 0)

		// payAndWait deliberately submits payment twice. Each order transition
		// generates one event, while separate link rotations each generate one.
		order := payAndWait(t, owner, pending)
		subID := order.SubscriptionID
		action := "/api/admin/subscriptions/" + subID
		reason := contract.Reason{Reason: "private-note-" + rand.Text()}
		admin.request(t, "POST", action+"/pause", reason, 200)
		admin.request(t, "POST", action+"/pause", reason, 409)
		admin.request(t, "POST", action+"/resume", reason, 200)
		old := issue(t, owner, subID, credentials.Password)
		current := issue(t, owner, subID, credentials.Password)
		owner.request(t, "GET", old, nil, 404)
		checkAdminInboxEmpty(t, pool, admin)

		// Failing a later audit write must also undo the notification, the
		// subscription change and the replacement of the existing link.
		_, err = pool.ExecContext(ctx, "ALTER TABLE audit_log RENAME TO unavailable_audit_log")
		require.NoError(t, err)
		admin.request(t, "POST", action+"/pause", reason, 500)
		owner.request(t, "POST", "/api/subscriptions/"+subID+"/link", contract.LinkRequest{Password: credentials.Password}, 500)
		require.Equal(t, "active", onlySubscription(t, owner).Status)
		owner.request(t, "GET", current, nil, 200)

		want := []struct{ kind, resource string }{
			{"subscription.link", subID}, {"subscription.link", subID},
			{"subscription.resume", subID}, {"subscription.pause", subID},
			{"delivery.delivered", order.ID}, {"payment.applied", order.ID},
		}
		checkUnread(t, owner, len(want))
		data := owner.request(t, "GET", notificationsPath, nil, 200)
		for _, private := range []string{
			"/sub/", strings.TrimPrefix(old, "/sub/"), strings.TrimPrefix(current, "/sub/"),
			reason.Reason, credentials.Password, credentials.Email, "operator@example.test", "demo-" + order.ID,
		} {
			require.False(t, bytes.Contains(data, []byte(private)), "private data in notification feed")
		}
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		var page contract.NotificationPage
		require.True(t, decoder.Decode(&page) == nil, "unexpected fields in notification feed")
		require.Equal(t, len(want), page.UnreadCount)
		require.Empty(t, page.NextBefore)
		require.Len(t, page.Items, len(want))
		for i, item := range page.Items {
			require.Regexp(t, "^[1-9][0-9]*$", item.ID)
			require.Equal(t, want[i].kind, item.Kind)
			require.Equal(t, want[i].resource, item.ResourceID)
			require.Equal(t, order.PlanName, item.Label)
			require.False(t, item.Read)
			_, err := time.Parse(time.RFC3339Nano, item.CreatedAt)
			require.NoError(t, err)
		}
	})
}
