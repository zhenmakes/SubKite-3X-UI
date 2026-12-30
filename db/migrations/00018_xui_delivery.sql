-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
-- No existing payment or subscription can opt into writes by changing config.
ALTER TABLE orders ADD COLUMN xui_delivery boolean NOT NULL DEFAULT false;
ALTER TABLE subscriptions ADD COLUMN xui_delivery boolean NOT NULL DEFAULT false;
ALTER TABLE subscriptions ADD COLUMN xui_sync_pending boolean NOT NULL DEFAULT false;
CREATE TABLE xui_clients (
    subscription_id text PRIMARY KEY NOT NULL REFERENCES subscriptions(id),
    panel_id text NOT NULL REFERENCES managed_panels(id),
    identity_box bytea NOT NULL CHECK(length(identity_box)>28),
    unconfirmed boolean NOT NULL DEFAULT false,
    access_revision bigint NOT NULL DEFAULT 0,
    applied_revision bigint NOT NULL DEFAULT 0,
    next_check bigint NOT NULL DEFAULT 0,
    lease_until bigint NOT NULL DEFAULT 0,
    lease_id text NOT NULL DEFAULT ''
);
CREATE INDEX xui_due ON xui_clients(panel_id,next_check);

-- +goose Down
-- Never discard the only binding for an externally provisioned account.
CREATE TEMP TABLE xui_downgrade_guard (
    compatible integer CONSTRAINT restore_pre_xui_backup CHECK(compatible=1)
);
INSERT INTO xui_downgrade_guard(compatible)
SELECT 0 WHERE EXISTS (SELECT 1 FROM xui_clients)
    OR EXISTS (SELECT 1 FROM subscriptions WHERE xui_delivery)
    OR EXISTS (SELECT 1 FROM orders WHERE xui_delivery);
DROP TABLE xui_downgrade_guard;
DROP TABLE xui_clients;
ALTER TABLE subscriptions DROP COLUMN xui_sync_pending;
ALTER TABLE subscriptions DROP COLUMN xui_delivery;
ALTER TABLE orders DROP COLUMN xui_delivery;
