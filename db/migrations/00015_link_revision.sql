-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.


-- +goose Up
ALTER TABLE subscriptions ADD COLUMN link_revision bigint NOT NULL DEFAULT 0 CHECK (link_revision >= 0);
UPDATE subscriptions SET link_revision=1 WHERE link_hash IS NOT NULL;

-- +goose Down
ALTER TABLE subscriptions DROP COLUMN link_revision;
