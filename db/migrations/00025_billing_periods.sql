-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
-- Preserve the fixed-day, cumulative-quota model for all existing rows.
ALTER TABLE plans ADD COLUMN periods text NOT NULL DEFAULT '[]';
ALTER TABLE orders ADD COLUMN months integer NOT NULL DEFAULT 0 CHECK (months IN (0,1,3,6,12) AND (months=0 OR (days=0 AND kind<>'topup')));
ALTER TABLE subscriptions ADD COLUMN monthly_quota_bytes bigint NOT NULL DEFAULT 0 CHECK (monthly_quota_bytes>=0);
ALTER TABLE subscriptions ADD COLUMN cycle_base_bytes bigint NOT NULL DEFAULT 0 CHECK (cycle_base_bytes>=0);
ALTER TABLE subscriptions ADD COLUMN term_months integer NOT NULL DEFAULT 0 CHECK (term_months>=0);
ALTER TABLE subscriptions ADD COLUMN cycle_anchor_at timestamptz;
ALTER TABLE subscriptions ADD COLUMN next_reset_at timestamptz;
ALTER TABLE subscriptions ADD COLUMN reset_previous_quota bigint NOT NULL DEFAULT 0 CHECK (reset_previous_quota>=0);
CREATE INDEX subscription_reset_due ON subscriptions(next_reset_at) WHERE monthly_quota_bytes>0;

-- +goose Down
CREATE TEMP TABLE billing_periods_guard (
    compatible integer CONSTRAINT restore_pre_billing_periods_backup CHECK(compatible=1)
);
INSERT INTO billing_periods_guard(compatible)
SELECT 0 WHERE EXISTS (SELECT 1 FROM plans WHERE periods<>'[]')
    OR EXISTS (SELECT 1 FROM orders WHERE months<>0)
    OR EXISTS (SELECT 1 FROM subscriptions WHERE monthly_quota_bytes<>0);
DROP TABLE billing_periods_guard;
DROP INDEX subscription_reset_due;
ALTER TABLE subscriptions DROP COLUMN reset_previous_quota;
ALTER TABLE subscriptions DROP COLUMN next_reset_at;
ALTER TABLE subscriptions DROP COLUMN cycle_anchor_at;
ALTER TABLE subscriptions DROP COLUMN term_months;
ALTER TABLE subscriptions DROP COLUMN cycle_base_bytes;
ALTER TABLE subscriptions DROP COLUMN monthly_quota_bytes;
ALTER TABLE orders DROP COLUMN months;
ALTER TABLE plans DROP COLUMN periods;
