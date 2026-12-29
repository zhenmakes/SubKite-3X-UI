// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package tickets

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/testdb"
)

func TestSupportGrantAndPersonalTicketScope(t *testing.T) {
	testdb.Each(t, func(t *testing.T, pool *db.DB) {
		ctx := t.Context()
		owner, agent, admin := actors(t, pool)
		id, err := Create(ctx, pool, owner, sampleTicket())
		require.NoError(t, err)
		reply := Reply{RequestID: "reply-one", Body: "请确认", Revision: 1}
		require.ErrorIs(t, Respond(ctx, pool, agent, true, id, reply), sql.ErrNoRows)
		exec(t, pool, "UPDATE users SET support_enabled=true,support_revision=2 WHERE id=$1", agent)
		// The personal route never inherits staff access to other tickets.
		require.ErrorIs(t, Respond(ctx, pool, agent, false, id, reply), sql.ErrNoRows)
		require.NoError(t, Respond(ctx, pool, agent, true, id, reply))
		checkTicket(t, pool, id, "waiting_user", 2)
		countRows(t, pool, 1, "notifications WHERE owner_id=$1 AND kind='ticket.replied'", owner)

		personal, err := Create(ctx, pool, agent, sampleTicket())
		require.NoError(t, err)
		mine := Reply{RequestID: "personal", Body: "补充描述", Revision: 1}
		require.NoError(t, Respond(ctx, pool, agent, false, personal, mine))
		checkTicket(t, pool, personal, "waiting_staff", 2)
		countRows(t, pool, 0, "ticket_messages WHERE ticket_id=$1 AND staff", personal)

		// A request authenticated before revocation must be denied in the
		// write transaction, even when replaying an earlier operation.
		exec(t, pool, "UPDATE users SET support_enabled=false,support_revision=3 WHERE id=$1", agent)
		require.ErrorIs(t, Respond(ctx, pool, agent, true, id, reply), sql.ErrNoRows)
		closeTicket := Reply{RequestID: "close-one", Body: "已解决", Revision: 2, Close: true}
		require.ErrorIs(t, Respond(ctx, pool, agent, true, id, closeTicket), sql.ErrNoRows)
		exec(t, pool, "UPDATE users SET disabled_at=CURRENT_TIMESTAMP WHERE id=$1", agent)
		require.ErrorIs(t, Respond(ctx, pool, agent, true, id, closeTicket), sql.ErrNoRows)
		require.ErrorIs(t, Respond(ctx, pool, agent, false, personal, closeTicket), sql.ErrNoRows)
		checkTicket(t, pool, id, "waiting_user", 2)
		require.NoError(t, Respond(ctx, pool, admin, true, id, closeTicket))
		checkTicket(t, pool, id, "closed", 3)
		countRows(t, pool, 2, "notifications WHERE owner_id=$1", owner)
	})
}
