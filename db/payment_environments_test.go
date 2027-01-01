// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package db_test

import (
	"os"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/testdb"
)

func TestPaymentEnvironmentUpgrade(t *testing.T) {
	testdb.EachEmpty(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		path, dialect, version := "migrations", goose.DialectPostgres, int64(22)
		if pool.SQLite() {
			path, dialect, version = "sqlite", goose.DialectSQLite3, 21
		}
		p, err := goose.NewProvider(dialect, pool.DB, os.DirFS(path))
		require.NoError(t, err)
		_, err = p.UpTo(ctx, version-1)
		require.NoError(t, err)
		exec := func(query string) {
			t.Helper()
			_, err := pool.ExecContext(ctx, query)
			require.NoError(t, err)
		}
		exec("INSERT INTO users(id,email,password_hash) VALUES ('87dfd672-52c0-487a-843a-8875529514ab','user@example.test','locked')")
		exec(`INSERT INTO orders(id,owner_id,request_id,kind,plan_id,plan_name,amount_minor,currency,days,quota_bytes)
		 VALUES ('a','87dfd672-52c0-487a-843a-8875529514ab','first','purchase','duo','套餐',1900,'CNY',30,1073741824),
		        ('b','87dfd672-52c0-487a-843a-8875529514ab','second','purchase','duo','套餐',1900,'CNY',30,1073741824)`)
		exec("INSERT INTO alipay_attempts(order_id,out_trade_no,revision) VALUES ('a','original',1)")
		exec("INSERT INTO stripe_attempts(order_id,request_id,revision) VALUES ('b','original',1)")
		_, err = p.UpTo(ctx, version)
		require.NoError(t, err)
		_, err = p.Down(ctx)
		require.NoError(t, err)
		_, err = p.UpTo(ctx, version)
		require.NoError(t, err)
		exec("INSERT INTO stripe_settings(revision,sandbox) VALUES (2,false)")
		_, err = p.Down(ctx)
		require.ErrorContains(t, err, "restore_pre_environment_backup")
		var count int
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM payment_sources WHERE sandbox").Scan(&count))
		require.Equal(t, 2, count)
		_, err = p.UpTo(ctx, version+1)
		require.NoError(t, err)
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM payment_sources WHERE sandbox").Scan(&count))
		require.Equal(t, 2, count)
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM epusdt_settings WHERE enabled").Scan(&count))
		require.Zero(t, count)
		_, err = p.Down(ctx)
		require.NoError(t, err)
		_, err = p.UpTo(ctx, version+1)
		require.NoError(t, err)
		exec("INSERT INTO epusdt_settings(revision) VALUES (2)")
		_, err = p.Down(ctx)
		require.ErrorContains(t, err, "restore_pre_epusdt_backup")

		// Old orders (including manually approved test clients) remain
		// outside automatic delivery regardless of future panel settings.
		exec("UPDATE orders SET xui_delivery=true WHERE id='b'")
		_, err = p.UpTo(ctx, version+2)
		require.NoError(t, err)
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM orders WHERE NOT auto_delivery AND auto_panel_id=''").Scan(&count))
		require.Equal(t, 2, count)
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM orders WHERE xui_delivery").Scan(&count))
		require.Equal(t, 1, count)
		_, err = p.Down(ctx)
		require.NoError(t, err)
		_, err = p.UpTo(ctx, version+2)
		require.NoError(t, err)
		exec("UPDATE plans SET auto_delivery=true WHERE id='duo'")
		_, err = p.Down(ctx)
		require.ErrorContains(t, err, "restore_pre_auto_delivery_backup")

		_, err = p.UpTo(ctx, version+3)
		require.NoError(t, err)
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM orders WHERE days=30 AND months=0").Scan(&count))
		require.Equal(t, 2, count)
		_, err = p.Down(ctx)
		require.NoError(t, err)
		_, err = p.UpTo(ctx, version+3)
		require.NoError(t, err)
		exec("UPDATE orders SET days=0,months=3 WHERE id='a'")
		_, err = p.Down(ctx)
		require.ErrorContains(t, err, "restore_pre_billing_periods_backup")

		// Upgrading an existing installation never opts users in to email.
		_, err = p.UpTo(ctx, version+4)
		require.NoError(t, err)
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM site_settings WHERE verify_registration OR password_recovery").Scan(&count))
		require.Zero(t, count)
		_, err = p.Down(ctx)
		require.NoError(t, err)
		_, err = p.UpTo(ctx, version+4)
		require.NoError(t, err)
		exec("INSERT INTO mail_templates(kind,subject,body,revision) VALUES ('test','测试','测试邮件',2)")
		_, err = p.Down(ctx)
		require.ErrorContains(t, err, "restore_pre_account_mail_backup")

		// In-flight account mail and its code survive expansion of the type
		// checks, including SQLite's table rebuild and a compatible rollback.
		exec("INSERT INTO auth_email_codes(recipient_hash,purpose,code_hash,expires_at) VALUES ('key','register','dummy',1)")
		_, err = pool.ExecContext(ctx, `INSERT INTO mail_deliveries(id,kind,recipient,payload,created_at,updated_at,expires_at,next_at)
			VALUES ('queued','register','***',$1,1,1,2,1)`, []byte{1, 2, 3})
		require.NoError(t, err)
		for i := 0; i < 2; i++ {
			_, err = p.UpTo(ctx, version+5)
			require.NoError(t, err)
			var payload []byte
			require.NoError(t, pool.QueryRowContext(ctx, "SELECT payload FROM mail_deliveries WHERE id='queued'").Scan(&payload))
			require.Equal(t, []byte{1, 2, 3}, payload)
			require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM auth_email_codes WHERE recipient_hash='key'").Scan(&count))
			require.Equal(t, 1, count)
			require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM mail_templates WHERE kind='test' AND revision=2").Scan(&count))
			require.Equal(t, 1, count)
			if i == 0 {
				_, err = p.Down(ctx)
				require.NoError(t, err)
			}
		}
		exec("INSERT INTO notification_preferences(owner_id) VALUES ('87dfd672-52c0-487a-843a-8875529514ab')")
		_, err = p.Down(ctx)
		require.ErrorContains(t, err, "restore_pre_reminders_backup")

		// An old Alipay order is queryable. A Stripe binding with a missing
		// session must never cause a second checkout on upgrade.
		_, err = p.UpTo(ctx, version+6)
		require.NoError(t, err)
		checkSchedule := func(want string) {
			t.Helper()
			var id string
			require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM payment_checks").Scan(&count))
			require.Equal(t, 1, count)
			require.NoError(t, pool.QueryRowContext(ctx, "SELECT order_id FROM payment_checks WHERE state='pending' AND attempts=0 AND next_at>0").Scan(&id))
			require.Equal(t, want, id)
		}
		checkSchedule("a")
		_, err = p.Down(ctx)
		require.NoError(t, err)
		exec("UPDATE orders SET pay_before='2020-01-01 00:00:00' WHERE id='a'")
		exec("UPDATE stripe_attempts SET session_id='test_session' WHERE order_id='b'")
		exec("UPDATE orders SET status='cancelled' WHERE id='b'")
		_, err = p.UpTo(ctx, version+6)
		require.NoError(t, err)
		checkSchedule("b")
		exec("UPDATE payment_checks SET attempts=1,state='attention',next_at=0")
		_, err = p.Down(ctx)
		require.ErrorContains(t, err, "restore_pre_payment_checks_backup")

		for i := 0; i < 2; i++ {
			_, err = p.UpTo(ctx, version+7)
			require.NoError(t, err)
			require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM order_refunds").Scan(&count))
			require.Zero(t, count)
			require.NoError(t, pool.QueryRowContext(ctx, "SELECT count(*) FROM payment_checks WHERE state='attention' AND attempts=1").Scan(&count))
			require.Equal(t, 1, count)
			if i == 0 {
				_, err = p.Down(ctx)
				require.NoError(t, err)
			}
		}
		exec(`INSERT INTO order_refunds(order_id,request_id,state,reason,was_paused,live,amount_minor,created_at,updated_at)
			VALUES ('a','test','requested','test request',false,false,100,1,1)`)
		_, err = p.Down(ctx)
		require.ErrorContains(t, err, "restore_pre_after_sales_backup")
	})
}
