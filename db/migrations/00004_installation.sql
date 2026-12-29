-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
CREATE TABLE installation (
    id integer PRIMARY KEY CHECK (id = 1),
    initialized boolean NOT NULL DEFAULT false,
    app_secret bytea CHECK (length(app_secret) = 32)
);

-- Preserve existing installations, including disabled administrator accounts.
INSERT INTO installation(id, initialized)
VALUES (1, EXISTS (SELECT 1 FROM users WHERE role = 'admin'));

-- +goose Down
DROP TABLE installation;
