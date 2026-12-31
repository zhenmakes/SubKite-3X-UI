// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

// Package demopanel simulates independent line bindings in the local DB.
// Separate commits allow testing a crash after the remote write.
package demopanel

import (
	"context"
	"database/sql"
	"time"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/commerce"
)

type Panel struct {
	Pool    *db.DB
	Offline string
}

type binding struct {
	version int32
	quota   int64
	expiry  sql.NullTime
}

func (b binding) matches(t commerce.Target) bool {
	return b.version == t.Version && b.quota == t.Quota && b.expiry.Valid == !t.Expires.IsZero() &&
		(!b.expiry.Valid || b.expiry.Time.Equal(t.Expires.Truncate(time.Microsecond)))
}

func (p Panel) Ensure(ctx context.Context, t commerce.Target) error {
	if t.Line == p.Offline || p.Offline == "ALL" {
		return commerce.ErrUnavailable
	}
	exp := sql.NullTime{Time: t.Expires.Truncate(time.Microsecond), Valid: !t.Expires.IsZero()}
	_, err := p.Pool.ExecContext(ctx, `INSERT INTO demo_bindings AS b(subscriber,line,version,quota_bytes,expires_at)
 VALUES($1,$2,$3,$4,$5)
 ON CONFLICT(subscriber,line) DO UPDATE SET version=excluded.version,quota_bytes=excluded.quota_bytes,expires_at=excluded.expires_at
 WHERE b.version<excluded.version OR
       (b.version=excluded.version AND b.expires_at IS NULL AND excluded.expires_at IS NOT NULL)`, t.Subscriber, t.Line, t.Version, t.Quota, exp)
	if err != nil {
		return err
	}
	var b binding
	err = p.Pool.QueryRowContext(ctx, "SELECT version,quota_bytes,expires_at FROM demo_bindings WHERE subscriber=$1 AND line=$2", t.Subscriber, t.Line).Scan(&b.version, &b.quota, &b.expiry)
	if err != nil {
		return err
	}
	if !b.matches(t) {
		return commerce.ErrConflict
	}
	return nil
}

// ResetQuota preserves the version and expiry. A partial or stale set of
// local bindings must roll back together with the monthly rollover.
func (p Panel) ResetQuota(ctx context.Context, tx *sql.Tx, targets []commerce.Target, quota int64) error {
	if len(targets) == 0 {
		return commerce.ErrConflict
	}
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM demo_bindings WHERE subscriber=$1", targets[0].Subscriber).Scan(&count); err != nil {
		return err
	}
	if count != len(targets) {
		return commerce.ErrConflict
	}
	for _, t := range targets {
		res, err := tx.ExecContext(ctx, `UPDATE demo_bindings SET quota_bytes=$1
			WHERE subscriber=$2 AND line=$3 AND version=$4 AND quota_bytes=$5 AND expires_at=$6`,
			quota, t.Subscriber, t.Line, t.Version, t.Quota, t.Expires.UTC())
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return commerce.ErrConflict
		}
	}
	return nil
}

// Check reads the subscription's bindings in a single query. Unknown line
// codes are included as mismatches so a caller can verify the exact set.
func (p Panel) Check(ctx context.Context, targets []commerce.Target) (map[string]bool, error) {
	if len(targets) == 0 {
		return nil, commerce.ErrUnavailable
	}
	subscriber := targets[0].Subscriber
	want := make(map[string]commerce.Target, len(targets))
	for _, t := range targets {
		if _, duplicate := want[t.Line]; duplicate || t.Subscriber != subscriber {
			return nil, commerce.ErrUnavailable
		}
		want[t.Line] = t
	}
	rows, err := p.Pool.QueryContext(ctx, "SELECT line,version,quota_bytes,expires_at FROM demo_bindings WHERE subscriber=$1", subscriber)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	applied := make(map[string]bool, len(targets))
	for rows.Next() {
		var line string
		var b binding
		if err = rows.Scan(&line, &b.version, &b.quota, &b.expiry); err != nil {
			return nil, err
		}
		t, ok := want[line]
		applied[line] = ok && b.matches(t)
	}
	return applied, rows.Err()
}
