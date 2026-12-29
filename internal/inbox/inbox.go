// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

// Package inbox persists private in-app messages in the originating transaction.
package inbox

import (
	"context"
	"database/sql"
)

// Add accepts only public event metadata. Do not pass administrator notes,
// payment identifiers, credentials, or full links as labels or resource IDs.
func Add(ctx context.Context, tx *sql.Tx, owner, kind, resourceID, label string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO notifications(owner_id,kind,resource_id,label)
    VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING`, owner, kind, resourceID, label)
	return err
}
