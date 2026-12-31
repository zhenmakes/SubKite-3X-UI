-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
-- All existing attempts were made using sandbox credentials. Resolve the
-- environment from the immutable revision, never from the current switch.
ALTER TABLE alipay_settings ADD COLUMN sandbox boolean NOT NULL DEFAULT true CHECK (sandbox IN (0,1));
ALTER TABLE stripe_settings ADD COLUMN sandbox boolean NOT NULL DEFAULT true CHECK (sandbox IN (0,1));

CREATE VIEW payment_sources AS
SELECT a.order_id, 'alipay' AS provider, c.sandbox
FROM alipay_attempts a JOIN alipay_settings c ON c.revision=a.revision
UNION ALL
SELECT a.order_id, 'stripe' AS provider, c.sandbox
FROM stripe_attempts a JOIN stripe_settings c ON c.revision=a.revision;

-- +goose Down
CREATE TEMP TABLE environment_downgrade_guard (
    compatible integer CONSTRAINT restore_pre_environment_backup CHECK(compatible=1)
);
INSERT INTO environment_downgrade_guard(compatible)
SELECT 0 WHERE EXISTS (SELECT 1 FROM alipay_settings WHERE NOT sandbox)
    OR EXISTS (SELECT 1 FROM stripe_settings WHERE NOT sandbox);
DROP TABLE environment_downgrade_guard;
DROP VIEW payment_sources;
ALTER TABLE stripe_settings DROP COLUMN sandbox;
ALTER TABLE alipay_settings DROP COLUMN sandbox;
