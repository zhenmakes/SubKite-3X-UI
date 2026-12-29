-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
CREATE TABLE managed_panels (
    id text PRIMARY KEY NOT NULL,
    name text NOT NULL UNIQUE CHECK (length(name) BETWEEN 1 AND 48),
    origin text NOT NULL,
    has_base_path boolean NOT NULL,
    credentials bytea NOT NULL CHECK (length(credentials) > 28),
    enabled boolean NOT NULL,
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0),
    check_status text NOT NULL DEFAULT 'unchecked'
        CHECK (check_status IN ('unchecked','online','denied','timeout','tls','blocked','unreachable','invalid','key_error')),
    checked_at text NOT NULL DEFAULT '',
    latency_ms integer NOT NULL DEFAULT 0 CHECK (latency_ms >= 0),
    snapshot text NOT NULL DEFAULT '',
    CHECK ((check_status = 'online') = (snapshot <> '')),
    CHECK ((check_status = 'unchecked') = (checked_at = ''))
);

-- +goose Down
DROP TABLE managed_panels;
