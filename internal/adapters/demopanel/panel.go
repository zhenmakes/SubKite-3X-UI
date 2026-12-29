// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

// Package demopanel simulates two independent panel bindings in the local DB.
// Separate commits allow testing a crash after the remote write.
package demopanel

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"subkite.local/subscriptions/internal/commerce"
)

type Panel struct {
	Pool    *pgxpool.Pool
	Offline string
}

func (p Panel) Ensure(ctx context.Context, t commerce.Target) error {
	if t.Line == p.Offline || p.Offline == "ALL" {
		return commerce.ErrUnavailable
	}
	exp := pgtype.Timestamptz{Time: t.Expires, Valid: !t.Expires.IsZero()}
	_, err := p.Pool.Exec(ctx, `INSERT INTO demo_bindings AS b(subscriber,line,version,quota_bytes,expires_at)
 VALUES($1,$2,$3,$4,$5)
 ON CONFLICT(subscriber,line) DO UPDATE SET version=excluded.version,quota_bytes=excluded.quota_bytes,expires_at=excluded.expires_at
 WHERE b.version<excluded.version OR
       (b.version=excluded.version AND b.expires_at IS NULL AND excluded.expires_at IS NOT NULL)`, t.Subscriber, t.Line, t.Version, t.Quota, exp)
	if err != nil {
		return err
	}
	var version int32
	var quota int64
	var expiry pgtype.Timestamptz
	err = p.Pool.QueryRow(ctx, "SELECT version,quota_bytes,expires_at FROM demo_bindings WHERE subscriber=$1 AND line=$2", t.Subscriber, t.Line).Scan(&version, &quota, &expiry)
	if err != nil {
		return err
	}
	if version != t.Version || quota != t.Quota || expiry.Valid != exp.Valid || (expiry.Valid && !expiry.Time.Equal(exp.Time.Truncate(time.Microsecond))) {
		return commerce.ErrConflict
	}
	return nil
}
