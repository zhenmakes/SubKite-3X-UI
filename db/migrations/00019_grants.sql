-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
-- All receipts before this migration came from the retired local simulator.
-- Keep both the original evidence and the price snapshot intact.
ALTER TABLE orders ADD COLUMN legacy_payment boolean NOT NULL DEFAULT false;
ALTER TABLE orders ADD COLUMN granted_at timestamptz;
UPDATE orders SET legacy_payment=true
    WHERE paid_at IS NOT NULL OR id IN (SELECT order_id FROM payment_events);

-- +goose Down
-- A downgrade would strip the provenance of grants or verified receipts.
CREATE TEMP TABLE grant_downgrade_guard (
    compatible integer CONSTRAINT restore_pre_grant_backup CHECK(compatible=1)
);
INSERT INTO grant_downgrade_guard(compatible)
SELECT 0 WHERE EXISTS (SELECT 1 FROM orders WHERE granted_at IS NOT NULL)
    OR EXISTS (SELECT 1 FROM payment_events e JOIN orders o ON o.id=e.order_id WHERE NOT o.legacy_payment);
DROP TABLE grant_downgrade_guard;
ALTER TABLE orders DROP COLUMN granted_at;
ALTER TABLE orders DROP COLUMN legacy_payment;
