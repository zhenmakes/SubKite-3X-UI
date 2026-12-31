-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
CREATE TABLE epusdt_settings (
    revision integer PRIMARY KEY CHECK (revision > 0),
    enabled boolean NOT NULL DEFAULT false CHECK (enabled IN (0,1)),
    gateway_url text NOT NULL DEFAULT '',
    pid text NOT NULL DEFAULT '',
    secret_key blob CHECK (length(secret_key) >= 29),
    CHECK (NOT enabled OR (gateway_url <> '' AND pid <> '' AND secret_key IS NOT NULL))
);
INSERT INTO epusdt_settings(revision) VALUES (1);

-- Persist the merchant reference before calling the gateway. Only a successful
-- creation response supplies the immutable quote used to verify a receipt.
CREATE TABLE epusdt_attempts (
    order_id text PRIMARY KEY NOT NULL REFERENCES orders(id),
    revision integer NOT NULL REFERENCES epusdt_settings(revision),
    merchant_no text NOT NULL UNIQUE,
    trade_id text,
    actual_amount text NOT NULL DEFAULT '',
    receive_address text NOT NULL DEFAULT '',
    expires_at bigint NOT NULL DEFAULT 0,
    last_query_at bigint NOT NULL DEFAULT 0,
    UNIQUE (revision, trade_id),
    CHECK (trade_id IS NULL OR (actual_amount <> '' AND receive_address <> '' AND expires_at > 0))
);

DROP VIEW payment_sources;
CREATE VIEW payment_sources AS
SELECT a.order_id, 'alipay' AS provider, c.sandbox
FROM alipay_attempts a JOIN alipay_settings c ON c.revision=a.revision
UNION ALL
SELECT a.order_id, 'stripe' AS provider, c.sandbox
FROM stripe_attempts a JOIN stripe_settings c ON c.revision=a.revision
UNION ALL
SELECT order_id, 'epusdt' AS provider, false AS sandbox FROM epusdt_attempts;

-- +goose Down
CREATE TEMP TABLE epusdt_downgrade_guard (
    compatible integer CONSTRAINT restore_pre_epusdt_backup CHECK(compatible=1)
);
INSERT INTO epusdt_downgrade_guard(compatible)
SELECT 0 WHERE EXISTS (SELECT 1 FROM epusdt_attempts)
    OR EXISTS (SELECT 1 FROM epusdt_settings WHERE revision > 1);
DROP TABLE epusdt_downgrade_guard;
DROP VIEW payment_sources;
CREATE VIEW payment_sources AS
SELECT a.order_id, 'alipay' AS provider, c.sandbox
FROM alipay_attempts a JOIN alipay_settings c ON c.revision=a.revision
UNION ALL
SELECT a.order_id, 'stripe' AS provider, c.sandbox
FROM stripe_attempts a JOIN stripe_settings c ON c.revision=a.revision;
DROP TABLE epusdt_attempts;
DROP TABLE epusdt_settings;
