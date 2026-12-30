-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
-- Keep the small sync summary in panel lists. Only the inventory endpoint
-- and line binding checks need the full, allow-listed resource snapshot.
ALTER TABLE managed_panels ADD COLUMN inventory_summary text NOT NULL DEFAULT '';
CREATE TABLE panel_inventories (
    panel_id text PRIMARY KEY NOT NULL REFERENCES managed_panels(id) ON DELETE CASCADE,
    resources text NOT NULL CHECK (length(resources) > 0)
);

-- +goose Down
DROP TABLE panel_inventories;
ALTER TABLE managed_panels DROP COLUMN inventory_summary;
