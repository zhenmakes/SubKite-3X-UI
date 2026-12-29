-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
-- Keep the legacy used_bytes as the baseline. Only a later accepted sample
-- changes the total. Failed/late samples cannot replace known-good counters.
ALTER TABLE subscriptions ADD COLUMN usage_snapshot text NOT NULL DEFAULT '';
ALTER TABLE subscriptions ADD COLUMN usage_at timestamptz;
ALTER TABLE subscriptions ADD COLUMN usage_checked_at timestamptz;
ALTER TABLE subscriptions ADD COLUMN usage_review boolean NOT NULL DEFAULT false;

CREATE TABLE usage_reports (
    subscription_id text NOT NULL REFERENCES subscriptions(id),
    request_id text NOT NULL CHECK (length(request_id) BETWEEN 8 AND 128),
    version integer NOT NULL CHECK (version>0),
    observed_at timestamptz NOT NULL,
    counters text NOT NULL,
    accepted boolean NOT NULL,
    delta_bytes bigint NOT NULL CHECK (delta_bytes>=0),
    reason text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY(subscription_id,request_id)
);

-- +goose Down
-- Dropping trustworthy counter baselines would double bill subsequent samples.
CREATE TEMP TABLE subkite_usage_restore_backup (
    compatible integer CONSTRAINT restore_pre_usage_backup CHECK (compatible=1)
);
INSERT INTO subkite_usage_restore_backup(compatible)
SELECT 0 WHERE EXISTS (SELECT 1 FROM usage_reports)
    OR EXISTS (SELECT 1 FROM subscriptions WHERE usage_checked_at IS NOT NULL OR usage_snapshot<>'');
DROP TABLE subkite_usage_restore_backup;
DROP TABLE usage_reports;
ALTER TABLE subscriptions DROP COLUMN usage_review;
ALTER TABLE subscriptions DROP COLUMN usage_checked_at;
ALTER TABLE subscriptions DROP COLUMN usage_at;
ALTER TABLE subscriptions DROP COLUMN usage_snapshot;
