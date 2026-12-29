-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
ALTER TABLE orders ADD COLUMN review_pending integer NOT NULL DEFAULT 0 CHECK (review_pending>=0);
ALTER TABLE orders ADD COLUMN review_returned integer NOT NULL DEFAULT 0 CHECK (review_returned>=0);
CREATE TABLE payment_reviews (
    id integer PRIMARY KEY AUTOINCREMENT,
    transaction_id text NOT NULL UNIQUE REFERENCES payment_events(transaction_id),
    order_id text NOT NULL REFERENCES orders(id),
    code text NOT NULL CHECK (code IN ('legacy','duplicate','cancelled','expired','amount','currency','target')),
    state text NOT NULL DEFAULT 'open' CHECK (state IN ('open','checking','returned')),
    revision integer NOT NULL DEFAULT 1 CHECK (revision>0),
    created_at timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX payment_review_queue ON payment_reviews(state,id DESC);
CREATE INDEX payment_review_order ON payment_reviews(order_id,id DESC);

-- Older receipts do not include enough history to infer a reliable cause.
INSERT INTO payment_reviews(transaction_id,order_id,code,created_at,updated_at)
SELECT transaction_id,order_id,'legacy',created_at,created_at FROM payment_events
 WHERE result='review' ORDER BY created_at,transaction_id;
UPDATE orders SET review_pending=(SELECT COUNT(*) FROM payment_reviews r WHERE r.order_id=orders.id)
 WHERE EXISTS (SELECT 1 FROM payment_reviews r WHERE r.order_id=orders.id);

-- +goose Down
-- Preserve review decisions when the old schema cannot represent them.
CREATE TEMP TABLE subkite_review_restore_backup (
    compatible integer CONSTRAINT restore_pre_review_backup CHECK (compatible=1)
);
INSERT INTO subkite_review_restore_backup(compatible)
SELECT 0 WHERE EXISTS (SELECT 1 FROM payment_reviews WHERE state<>'open' OR code<>'legacy');
DROP TABLE subkite_review_restore_backup;
DROP TABLE payment_reviews;
ALTER TABLE orders DROP COLUMN review_returned;
ALTER TABLE orders DROP COLUMN review_pending;
