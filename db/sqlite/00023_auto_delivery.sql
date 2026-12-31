-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
-- Existing plans, orders, test clients and subscriptions stay in their original mode.
ALTER TABLE plans ADD COLUMN auto_delivery boolean NOT NULL DEFAULT false CHECK (auto_delivery IN (0,1));
ALTER TABLE orders ADD COLUMN auto_delivery boolean NOT NULL DEFAULT false CHECK (auto_delivery IN (0,1)) CHECK (NOT auto_delivery OR xui_delivery);
ALTER TABLE orders ADD COLUMN auto_panel_id text NOT NULL DEFAULT '' CHECK (auto_delivery = (auto_panel_id <> ''));
ALTER TABLE subscriptions ADD COLUMN auto_delivery boolean NOT NULL DEFAULT false CHECK (auto_delivery IN (0,1)) CHECK (NOT auto_delivery OR xui_delivery);
CREATE INDEX pending_auto_panel ON orders(auto_panel_id, pay_before) WHERE auto_delivery AND status='pending';

-- +goose Down
CREATE TEMP TABLE auto_delivery_guard (
    compatible integer CONSTRAINT restore_pre_auto_delivery_backup CHECK(compatible=1)
);
INSERT INTO auto_delivery_guard(compatible)
SELECT 0 WHERE EXISTS (SELECT 1 FROM plans WHERE auto_delivery)
    OR EXISTS (SELECT 1 FROM orders WHERE auto_delivery)
    OR EXISTS (SELECT 1 FROM subscriptions WHERE auto_delivery);
DROP TABLE auto_delivery_guard;
DROP INDEX pending_auto_panel;
ALTER TABLE subscriptions DROP COLUMN auto_delivery;
ALTER TABLE orders DROP COLUMN auto_panel_id;
ALTER TABLE orders DROP COLUMN auto_delivery;
ALTER TABLE plans DROP COLUMN auto_delivery;
