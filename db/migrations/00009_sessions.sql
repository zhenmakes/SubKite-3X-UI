-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
-- Management IDs are independent of the browser's authentication secret.
ALTER TABLE auth_sessions ADD COLUMN public_id text NOT NULL
    DEFAULT replace(CAST(gen_random_uuid() AS text),'-','') CHECK (length(public_id)=32);
ALTER TABLE auth_sessions ADD COLUMN device text NOT NULL DEFAULT '未知设备';
CREATE UNIQUE INDEX auth_sessions_public_id ON auth_sessions(public_id);

-- +goose Down
DROP INDEX auth_sessions_public_id;
ALTER TABLE auth_sessions DROP COLUMN public_id;
ALTER TABLE auth_sessions DROP COLUMN device;
