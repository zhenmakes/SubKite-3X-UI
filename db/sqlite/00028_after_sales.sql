-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
-- A refund hold cannot be lifted by the ordinary resume operation. Keep
-- the prior pause separately so a rejected request cannot restore access.
ALTER TABLE subscriptions ADD COLUMN refund_hold boolean NOT NULL DEFAULT false;
CREATE TABLE order_refunds (
    order_id text NOT NULL PRIMARY KEY REFERENCES orders(id),
    request_id text NOT NULL UNIQUE,
    state text NOT NULL CHECK (state IN ('requested','approved','processing','verifying','attention','refunded','failed','rejected')),
    revision integer NOT NULL DEFAULT 1 CHECK (revision>0),
    reason text NOT NULL,
    was_paused boolean NOT NULL,
    live boolean NOT NULL,
    amount_minor bigint NOT NULL CHECK (amount_minor>0),
    created_at bigint NOT NULL,
    updated_at bigint NOT NULL,
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts>=0),
    next_at bigint NOT NULL DEFAULT 0,
    CHECK ((state IN ('approved','processing','verifying')) = (next_at>0))
);
CREATE INDEX order_refunds_due ON order_refunds(next_at,order_id) WHERE next_at>0;

-- Non-monetary adjustments keep their own target version. They are neither
-- new orders nor receipts; later renewals retain all prior bonus days.
CREATE TABLE compensations (
    request_id text NOT NULL PRIMARY KEY,
    order_id text NOT NULL REFERENCES orders(id),
    subscription_id text NOT NULL REFERENCES subscriptions(id),
    actor_id text NOT NULL REFERENCES users(id),
    version integer NOT NULL CHECK (version>1),
    days integer NOT NULL CHECK (days BETWEEN 0 AND 365),
    quota_bytes bigint NOT NULL CHECK (quota_bytes BETWEEN 0 AND 1099511627776),
    reason text NOT NULL,
    created_at bigint NOT NULL,
    applied boolean NOT NULL DEFAULT false,
    CHECK ((days>0) <> (quota_bytes>0)),
    UNIQUE (subscription_id,version)
);
CREATE INDEX compensation_order ON compensations(order_id,version);

-- +goose Down
CREATE TEMP TABLE after_sales_guard (
    compatible integer CONSTRAINT restore_pre_after_sales_backup CHECK(compatible=1)
);
INSERT INTO after_sales_guard(compatible)
SELECT 0 WHERE EXISTS (SELECT 1 FROM order_refunds)
    OR EXISTS (SELECT 1 FROM compensations)
    OR EXISTS (SELECT 1 FROM subscriptions WHERE refund_hold);
DROP TABLE after_sales_guard;
DROP TABLE compensations;
DROP TABLE order_refunds;
ALTER TABLE subscriptions DROP COLUMN refund_hold;
