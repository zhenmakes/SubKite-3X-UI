-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
CREATE TABLE site_settings (
    id integer PRIMARY KEY CHECK (id = 1),
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0),
    site_name text NOT NULL DEFAULT 'SubKite' CHECK (length(site_name) BETWEEN 1 AND 48),
    logo_url text NOT NULL DEFAULT '' CHECK (length(logo_url) <= 1024),
    registration_enabled boolean NOT NULL DEFAULT true,
    smtp_enabled boolean NOT NULL DEFAULT false,
    smtp_host text NOT NULL DEFAULT '',
    smtp_port integer NOT NULL DEFAULT 587 CHECK (smtp_port BETWEEN 1 AND 65535),
    smtp_tls_mode text NOT NULL DEFAULT 'starttls' CHECK (smtp_tls_mode IN ('starttls', 'tls')),
    smtp_username text NOT NULL DEFAULT '',
    smtp_from_address text NOT NULL DEFAULT '',
    smtp_password bytea CHECK (length(smtp_password) >= 29),
    CHECK (NOT smtp_enabled OR (smtp_host <> '' AND smtp_from_address <> '')),
    CHECK (smtp_password IS NULL OR (smtp_host <> '' AND smtp_username <> ''))
);

INSERT INTO site_settings(id) VALUES (1);

-- +goose Down
DROP TABLE site_settings;
