// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package db_test

import (
	"crypto/rand"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/testdb"
)

func TestSessionScopeUpgrade(t *testing.T) {
	testdb.EachEmpty(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		path, dialect, previous := "migrations", goose.DialectPostgres, int64(15)
		if pool.SQLite() {
			path, dialect, previous = "sqlite", goose.DialectSQLite3, 14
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
		customer, support, admin := uuid.NewString(), uuid.NewString(), uuid.NewString()
		exec(`INSERT INTO users(id,email,password_hash,role,support_enabled) VALUES
			($1,'customer@example.test','disabled','user',false),
			($2,'support@example.test','disabled','user',true),
			($3,'admin@example.test','disabled','admin',false)`, customer, support, admin)
		exec("UPDATE installation SET initialized=true WHERE id=1")
		exec(`INSERT INTO orders(id,owner_id,request_id,kind,plan_id,plan_name,amount_minor,currency,days,quota_bytes)
			VALUES ('pending',$1,'previous','purchase','duo','原套餐',1900,'CNY',30,1073741824)`, customer)

		expires := time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond)
		type session struct {
			hash []byte
			id   string
		}
		old := make(map[string]session)
		for _, owner := range []string{customer, support, admin} {
			row := session{hash: make([]byte, 32)}
			rand.Read(row.hash)
			require.NoError(t, pool.QueryRowContext(ctx, `INSERT INTO auth_sessions(token_hash,user_id,expires_at,device)
				VALUES ($1,$2,$3,'旧设备') RETURNING public_id`, row.hash, owner, expires).Scan(&row.id))
			old[owner] = row
		}
		for attempt := range 2 {
			require.NoError(t, db.Migrate(ctx, pool))
			for _, owner := range []string{customer, support} {
				var deadline time.Time
				require.NoError(t, pool.QueryRowContext(ctx, `SELECT expires_at FROM auth_sessions
					WHERE user_id=$1 AND token_hash=$2 AND public_id=$3 AND device='旧设备' AND scope='user'`,
					owner, old[owner].hash, old[owner].id).Scan(&deadline))
				require.True(t, expires.Equal(deadline))
			}
			var adminSessions, identities, purchases int
			var initialized bool
			require.NoError(t, pool.QueryRowContext(ctx, `SELECT
				(SELECT COUNT(*) FROM auth_sessions WHERE user_id=$1 AND (token_hash=$2 OR scope<>'staff')),
				(SELECT COUNT(*) FROM users WHERE (id=$1 AND role='admin') OR (id=$3 AND support_enabled)
					OR (id=$4 AND role='user' AND NOT support_enabled)),
				(SELECT COUNT(*) FROM orders WHERE id='pending' AND owner_id=$4 AND status='pending'
					AND amount_minor=1900 AND quota_bytes=1073741824),
				(SELECT initialized FROM installation WHERE id=1)`,
				admin, old[admin].hash, support, customer).Scan(&adminSessions, &identities, &purchases, &initialized))
			require.Zero(t, adminSessions)
			require.Equal(t, 3, identities)
			require.Equal(t, 1, purchases)
			require.True(t, initialized)
			if attempt == 0 {
				// A restart must keep staff sessions issued by the upgraded server.
				exec("INSERT INTO auth_sessions(token_hash,user_id,expires_at,scope) VALUES ($1,$2,$3,'staff')",
					make([]byte, 32), admin, expires)
			}
		}
		var count int
		require.NoError(t, pool.QueryRowContext(ctx, "SELECT COUNT(*) FROM auth_sessions WHERE user_id=$1 AND scope='staff'", admin).Scan(&count))
		require.Equal(t, 1, count)
		_, err = pool.ExecContext(ctx, "UPDATE auth_sessions SET scope='unknown' WHERE user_id=$1", customer)
		require.Error(t, err)
	})
}

func TestSessionScopeDowngrade(t *testing.T) {
	testdb.EachEmpty(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		path, dialect, version := "migrations", goose.DialectPostgres, int64(16)
		if pool.SQLite() {
			path, dialect, version = "sqlite", goose.DialectSQLite3, 15
		}
		p, err := goose.NewProvider(dialect, pool.DB, os.DirFS(path))
		require.NoError(t, err)
		_, err = p.UpTo(ctx, version)
		require.NoError(t, err)
		customer, support, admin := uuid.NewString(), uuid.NewString(), uuid.NewString()
		_, err = pool.ExecContext(ctx, `INSERT INTO users(id,email,password_hash,role,support_enabled) VALUES
			($1,'customer@example.test','disabled','user',false),
			($2,'support@example.test','disabled','user',true),
			($3,'admin@example.test','disabled','admin',false)`, customer, support, admin)
		require.NoError(t, err)
		for _, tc := range []struct{ id, scope string }{
			{customer, "user"}, {support, "user"}, {support, "staff"}, {admin, "staff"},
		} {
			hash := make([]byte, 32)
			rand.Read(hash)
			_, err = pool.ExecContext(ctx, `INSERT INTO auth_sessions(token_hash,user_id,expires_at,scope)
				VALUES ($1,$2,$3,$4)`, hash, tc.id, time.Now().UTC().Add(time.Hour), tc.scope)
			require.NoError(t, err)
		}
		_, err = p.Down(ctx)
		require.NoError(t, err)
		var retained, total int
		require.NoError(t, pool.QueryRowContext(ctx, `SELECT COUNT(*),
			(SELECT COUNT(*) FROM auth_sessions WHERE user_id=$1) FROM auth_sessions`, customer).Scan(&total, &retained))
		require.Equal(t, 1, total)
		require.Equal(t, 1, retained)
	})
}
