-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
-- A support grant is separate from the administrator role. The grant never
-- promotes an account into unrestricted management.
ALTER TABLE users ADD COLUMN support_enabled boolean NOT NULL DEFAULT false
    CHECK (NOT support_enabled OR (role='user' AND disabled_at IS NULL));
ALTER TABLE users ADD COLUMN support_revision integer NOT NULL DEFAULT 1 CHECK (support_revision>0);

CREATE TRIGGER revoke_sessions_on_support_change
AFTER UPDATE OF support_enabled ON users
FOR EACH ROW WHEN (NEW.support_enabled IS DISTINCT FROM OLD.support_enabled)
EXECUTE FUNCTION revoke_user_sessions();

-- +goose Down
DROP TRIGGER revoke_sessions_on_support_change ON users;
ALTER TABLE users DROP COLUMN support_revision;
ALTER TABLE users DROP COLUMN support_enabled;
