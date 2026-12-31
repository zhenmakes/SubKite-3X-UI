-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
CREATE TABLE stripe_settings (
    revision integer PRIMARY KEY CHECK (revision > 0),
    enabled boolean NOT NULL DEFAULT false CHECK (enabled IN (0,1)),
    has_webhook boolean NOT NULL DEFAULT false CHECK (has_webhook IN (0,1)),
    credentials blob CHECK (length(credentials) >= 29),
    CHECK (credentials IS NOT NULL OR (NOT enabled AND NOT has_webhook))
);
INSERT INTO stripe_settings(revision) VALUES (1);

-- A checkout may have reached Stripe even when no response was received.
-- Reserve a durable idempotency key before making the first outbound call.
CREATE TABLE stripe_attempts (
    order_id text PRIMARY KEY NOT NULL REFERENCES orders(id),
    revision integer NOT NULL REFERENCES stripe_settings(revision),
    request_id text NOT NULL UNIQUE,
    session_id text UNIQUE,
    last_query_at bigint NOT NULL DEFAULT 0,
    created_at timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- +goose Down
CREATE TEMP TABLE stripe_downgrade_guard (
    compatible integer CONSTRAINT restore_pre_stripe_backup CHECK(compatible=1)
);
INSERT INTO stripe_downgrade_guard(compatible)
SELECT 0 WHERE EXISTS (SELECT 1 FROM stripe_attempts)
    OR EXISTS (SELECT 1 FROM stripe_settings WHERE credentials IS NOT NULL);
DROP TABLE stripe_downgrade_guard;
DROP TABLE stripe_attempts;
DROP TABLE stripe_settings;
