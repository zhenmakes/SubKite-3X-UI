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

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/testdb"
)

func TestPanelInventoryUpgrade(t *testing.T) {
	testdb.EachEmpty(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		path, dialect, previous := "migrations", goose.DialectPostgres, int64(16)
		if pool.SQLite() {
			path, dialect, previous = "sqlite", goose.DialectSQLite3, 15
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

		id, credentials := uuid.NewString(), make([]byte, 64)
		rand.Read(credentials)
		exec(`INSERT INTO managed_panels(id,name,origin,has_base_path,credentials,enabled,revision,
			check_status,checked_at,snapshot) VALUES ($1,'旧主控','https://panel.example.test',true,$2,
			true,7,'online','2026-12-01T00:00:00Z','{"version":"old"}')`, id, credentials)
		exec(`INSERT INTO service_lines(code,name,panel_id,inbound_id,revision)
			VALUES ('OLD','旧线路',$1,12,4)`, id)

		var wantSummary, wantResources string
		for attempt := range 2 {
			require.NoError(t, db.Migrate(ctx, pool))
			var summary, resources string
			require.NoError(t, pool.QueryRowContext(ctx, `SELECT p.inventory_summary,COALESCE(i.resources,'')
				FROM managed_panels p JOIN service_lines l ON l.panel_id=p.id
				LEFT JOIN panel_inventories i ON i.panel_id=p.id
				WHERE p.id=$1 AND p.credentials=$2 AND p.revision=7 AND p.check_status='online'
				AND p.snapshot='{"version":"old"}' AND l.code='OLD' AND l.inbound_id=12 AND l.revision=4`,
				id, credentials).Scan(&summary, &resources))
			require.Equal(t, wantSummary, summary)
			require.Equal(t, wantResources, resources)
			if attempt == 0 {
				wantSummary = `{"status":"ready","nodeCount":0,"inboundCount":1}`
				wantResources = `{"nodes":[],"inbounds":[{"id":12,"nodeId":0}]}`
				exec("UPDATE managed_panels SET inventory_summary=$1 WHERE id=$2", wantSummary, id)
				exec("INSERT INTO panel_inventories(panel_id,resources) VALUES ($1,$2)", id, wantResources)
			}
		}

		exec("UPDATE service_lines SET panel_id=NULL,inbound_id=NULL WHERE code='OLD'")
		exec("DELETE FROM managed_panels WHERE id=$1", id)
		var remaining int
		require.NoError(t, pool.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM panel_inventories WHERE panel_id=$1", id).Scan(&remaining))
		require.Zero(t, remaining)
	})
}
