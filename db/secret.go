// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package db

import (
	"context"
	"crypto/rand"
	"errors"
)

// AppSecret initializes a signing key only when configuration supplies none.
// Competing startups always read the same winning value. Never log this key.
func (d *DB) AppSecret(ctx context.Context) ([]byte, error) {
	const read = "SELECT app_secret FROM installation WHERE id=1"
	var key []byte
	if err := d.QueryRowContext(ctx, read).Scan(&key); err != nil {
		return nil, err
	}
	if key == nil {
		candidate := make([]byte, 32)
		rand.Read(candidate)
		if _, err := d.ExecContext(ctx, "UPDATE installation SET app_secret=$1 WHERE id=1 AND app_secret IS NULL", candidate); err != nil {
			return nil, err
		}
		if err := d.QueryRowContext(ctx, read).Scan(&key); err != nil {
			return nil, err
		}
	}
	if len(key) != 32 {
		return nil, errors.New("invalid stored application secret")
	}
	return key, nil
}
