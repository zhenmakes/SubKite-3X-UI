-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
-- New checkouts use the latest revision. An existing trade keeps its
-- original merchant and keys even after a rotation or shutdown.
CREATE TABLE alipay_settings (
    revision integer PRIMARY KEY CHECK (revision > 0),
    enabled boolean NOT NULL DEFAULT false CHECK (enabled IN (0,1)),
    app_id text NOT NULL DEFAULT '',
    seller_id text NOT NULL DEFAULT '',
    credentials blob CHECK (length(credentials) >= 29),
    CHECK ((credentials IS NULL AND NOT enabled AND app_id = '' AND seller_id = '')
        OR (credentials IS NOT NULL AND length(app_id) BETWEEN 1 AND 32 AND length(seller_id) BETWEEN 1 AND 32))
);
INSERT INTO alipay_settings(revision) VALUES (1);

CREATE TABLE alipay_attempts (
    order_id text NOT NULL PRIMARY KEY REFERENCES orders(id),
    out_trade_no text NOT NULL UNIQUE,
    revision integer NOT NULL REFERENCES alipay_settings(revision),
    last_query_at bigint NOT NULL DEFAULT 0,
    created_at timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- +goose Down
-- A downgrade must not discard a merchant's keys or pending trade bindings.
CREATE TEMP TABLE alipay_downgrade_guard (
    compatible integer CONSTRAINT restore_pre_alipay_backup CHECK(compatible=1)
);
INSERT INTO alipay_downgrade_guard(compatible)
SELECT 0 WHERE EXISTS (SELECT 1 FROM alipay_attempts)
    OR EXISTS (SELECT 1 FROM alipay_settings WHERE credentials IS NOT NULL);
DROP TABLE alipay_downgrade_guard;
DROP TABLE alipay_attempts;
DROP TABLE alipay_settings;
