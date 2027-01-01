-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
-- A successful receipt (including a review) retires the check in the
-- accounting transaction. No provider identifiers or credentials live here.
CREATE TABLE payment_checks (
    order_id text PRIMARY KEY NOT NULL REFERENCES orders(id),
    state text NOT NULL DEFAULT 'pending' CHECK (state IN
        ('pending','checking','unconfirmed','retrying','attention','finished','settled')),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts>=0),
    last_at bigint NOT NULL DEFAULT 0,
    next_at bigint NOT NULL CHECK (next_at>=0),
    CHECK ((state IN ('attention','finished','settled')) = (next_at=0))
);
CREATE INDEX payment_checks_due ON payment_checks(next_at,order_id) WHERE next_at>0;

-- Resume eligible recent checkouts when upgrading. Do not reconstruct a
-- missing Stripe session, initiate a payment, or query historical archives.
INSERT INTO payment_checks(order_id,next_at)
SELECT o.id, CAST(EXTRACT(EPOCH FROM CURRENT_TIMESTAMP) AS bigint)
FROM orders o
WHERE o.status IN ('pending','cancelled','expired') AND o.paid_at IS NULL
    AND o.granted_at IS NULL AND NOT o.legacy_payment AND o.subscription_id IS NULL
    AND o.review_pending=0 AND o.review_returned=0
    AND o.pay_before > CURRENT_TIMESTAMP - INTERVAL '24 hours'
    AND (EXISTS (SELECT 1 FROM alipay_attempts a WHERE a.order_id=o.id)
      OR EXISTS (SELECT 1 FROM stripe_attempts s WHERE s.order_id=o.id AND s.session_id<>''));

-- +goose Down
-- Preserve outstanding query history, especially unresolved exceptions.
CREATE TEMP TABLE payment_checks_guard (
    compatible integer CONSTRAINT restore_pre_payment_checks_backup CHECK(compatible=1)
);
INSERT INTO payment_checks_guard(compatible) SELECT 0 WHERE EXISTS (SELECT 1 FROM payment_checks WHERE attempts>0);
DROP TABLE payment_checks_guard;
DROP TABLE payment_checks;
