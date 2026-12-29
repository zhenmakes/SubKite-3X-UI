-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
CREATE TABLE notifications (
    id integer PRIMARY KEY AUTOINCREMENT,
    owner_id text NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (length(kind) BETWEEN 1 AND 64),
    resource_id text NOT NULL,
    label text NOT NULL,
    created_at timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP,
    read_at timestamp
);
CREATE INDEX notifications_owner ON notifications(owner_id,id DESC);
CREATE INDEX notifications_unread ON notifications(owner_id,id DESC) WHERE read_at IS NULL;
-- Retries of the same order state should never flood the inbox.
CREATE UNIQUE INDEX notifications_order_state ON notifications(owner_id,kind,resource_id)
    WHERE kind IN ('payment.applied','payment.review','delivery.partial','delivery.failed','delivery.delivered');

-- +goose Down
DROP TABLE notifications;
