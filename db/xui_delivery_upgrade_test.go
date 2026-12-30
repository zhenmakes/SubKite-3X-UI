// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package db_test

import (
	"crypto/rand"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/testdb"
)

func TestXUIDeliveryUpgrade(t *testing.T) {
	testdb.EachEmpty(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		path, dialect, previous := "migrations", goose.DialectPostgres, int64(17)
		if pool.SQLite() {
			path, dialect, previous = "sqlite", goose.DialectSQLite3, 16
		}
		p, err := goose.NewProvider(dialect, pool.DB, os.DirFS(path))
		require.NoError(t, err)
		_, err = p.UpTo(ctx, previous)
		require.NoError(t, err)
		exec := func(query string, args ...any) {
			t.Helper()
			_, err := pool.ExecContext(ctx, query, args...)
			require.NoError(t, err)
		}

		// Even snapshots already pointing at a panel used simulated delivery.
		owner, panel := uuid.NewString(), uuid.NewString()
		credentials, identity := make([]byte, 64), make([]byte, 64)
		rand.Read(credentials)
		rand.Read(identity)
		exec(`INSERT INTO users(id,email,password_hash) VALUES ($1,'legacy@example.test','disabled')`, owner)
		exec(`INSERT INTO managed_panels(id,name,origin,has_base_path,credentials,enabled)
			VALUES ($1,'旧主控','https://panel.example.test',false,$2,true)`, panel, credentials)
		exec(`INSERT INTO service_lines(code,name,panel_id,inbound_id) VALUES ('OLD','旧线路',$1,12)`, panel)
		ready := `[{"code":"OLD","name":"旧线路","status":"ready","panelId":"` + panel + `","inboundId":12}]`
		pending := strings.Replace(ready, "ready", "pending", 1)
		exec(`INSERT INTO subscriptions(id,owner_id,plan_id,plan_name,quota_bytes,used_bytes,version,
			delivered_version,line_snapshot) VALUES ('legacy',$1,'duo','旧套餐',8589934592,12345,2,2,$2)`, owner, ready)
		exec(`INSERT INTO orders(id,owner_id,request_id,kind,plan_id,plan_name,amount_minor,currency,days,
			quota_bytes,subscription_id,status,line_snapshot) VALUES
			('paid',$1,'r1','purchase','duo','旧套餐',1900,'CNY',30,8589934592,'legacy','delivered',$2),
			('waiting',$1,'r2','purchase','duo','旧套餐',1900,'CNY',30,8589934592,NULL,'pending',$3)`,
			owner, ready, pending)
		exec(`INSERT INTO demo_bindings(subscriber,line,version,quota_bytes) VALUES ('legacy','OLD',2,8589934592)`)

		checkLegacy := func() {
			t.Helper()
			var delivered, waiting, oldClientCount int
			var active, syncPending bool
			require.NoError(t, pool.QueryRowContext(ctx, `SELECT
				(SELECT COUNT(*) FROM orders WHERE id='paid' AND status='delivered' AND subscription_id='legacy'
					AND line_snapshot=$1 AND NOT xui_delivery),
				(SELECT COUNT(*) FROM orders WHERE id='waiting' AND status='pending' AND subscription_id IS NULL
					AND line_snapshot=$2 AND NOT xui_delivery),
				(SELECT COUNT(*) FROM xui_clients WHERE subscription_id='legacy'),
				s.xui_delivery,s.xui_sync_pending
				FROM subscriptions s JOIN demo_bindings d ON d.subscriber=s.id
				WHERE s.id='legacy' AND s.line_snapshot=$1 AND s.used_bytes=12345 AND s.version=2
					AND s.delivered_version=2 AND d.line='OLD' AND d.version=2 AND d.quota_bytes=s.quota_bytes`,
				ready, pending).Scan(&delivered, &waiting, &oldClientCount, &active, &syncPending))
			require.Equal(t, 1, delivered)
			require.Equal(t, 1, waiting)
			require.Zero(t, oldClientCount)
			require.False(t, active)
			require.False(t, syncPending)
		}

		// Pin rollback checks to this specific migration even as later ones land.
		_, err = p.UpTo(ctx, previous+1)
		require.NoError(t, err)
		checkLegacy()
		_, err = p.Down(ctx)
		require.NoError(t, err)
		_, err = p.UpTo(ctx, previous+1)
		require.NoError(t, err)
		checkLegacy()

		blockRollback := func() {
			t.Helper()
			_, err := p.Down(ctx)
			require.ErrorContains(t, err, "restore_pre_xui_backup")
		}
		// A pending order alone must protect the choice before a client exists.
		exec("UPDATE orders SET xui_delivery=true WHERE id='waiting'")
		blockRollback()
		exec("UPDATE orders SET xui_delivery=false WHERE id='waiting'")
		exec(`INSERT INTO subscriptions(id,owner_id,plan_id,plan_name,quota_bytes,xui_delivery)
			VALUES ('new',$1,'duo','新套餐',8589934592,true)`, owner)
		blockRollback()
		// The binding itself must suffice, independently of the two mode flags.
		exec("UPDATE subscriptions SET xui_delivery=false WHERE id='new'")
		exec(`INSERT INTO xui_clients(subscription_id,panel_id,identity_box,unconfirmed,next_check)
			VALUES ('new',$1,$2,true,123456)`, panel, identity)
		blockRollback()
		exec("UPDATE subscriptions SET xui_delivery=true,xui_sync_pending=true WHERE id='new'")
		for range 2 {
			require.NoError(t, db.Migrate(ctx, pool))
			checkLegacy()
			var retained int
			require.NoError(t, pool.QueryRowContext(ctx, `SELECT COUNT(*) FROM xui_clients c
				JOIN subscriptions s ON s.id=c.subscription_id
				WHERE s.id='new' AND s.xui_delivery AND s.xui_sync_pending
					AND c.panel_id=$1 AND c.identity_box=$2 AND c.unconfirmed AND c.next_check=123456`,
				panel, identity).Scan(&retained))
			require.Equal(t, 1, retained)
		}
	})
}
