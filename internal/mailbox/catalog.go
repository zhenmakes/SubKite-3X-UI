// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package mailbox

import (
	"context"
	"database/sql"
	"errors"

	"subkite.local/subscriptions/internal/store"
)

var ErrRevision = errors.New("mail template changed")

// Built-in templates start at revision one. Only an explicit edit writes a row.
func LoadTemplate(ctx context.Context, q store.DBTX, kind string) (Template, int, error) {
	for _, t := range Defaults() {
		if t.Kind != kind {
			continue
		}
		var rev int
		err := q.QueryRowContext(ctx, "SELECT subject,body,revision FROM mail_templates WHERE kind=$1", kind).Scan(&t.Subject, &t.Body, &rev)
		if errors.Is(err, sql.ErrNoRows) {
			return t, 1, nil
		}
		return t, rev, err
	}
	return Template{}, 0, sql.ErrNoRows
}

func SaveTemplate(ctx context.Context, tx *sql.Tx, t Template, rev int) error {
	if err := Validate(t); err != nil {
		return err
	}
	var res sql.Result
	var err error
	if rev == 1 {
		res, err = tx.ExecContext(ctx, `INSERT INTO mail_templates(kind,subject,body,revision)
			VALUES ($1,$2,$3,2) ON CONFLICT(kind) DO NOTHING`, t.Kind, t.Subject, t.Body)
	} else {
		res, err = tx.ExecContext(ctx, `UPDATE mail_templates SET subject=$2,body=$3,
			revision=revision+1 WHERE kind=$1 AND revision=$4`, t.Kind, t.Subject, t.Body, rev)
	}
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return ErrRevision
	}
	return err
}
