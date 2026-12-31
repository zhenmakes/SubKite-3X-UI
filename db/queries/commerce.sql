-- name: PlanForPurchase :one
SELECT * FROM plans WHERE id=$1 AND active FOR SHARE;
-- name: AvailablePlan :one
SELECT * FROM plans WHERE id=$1 AND active;
-- name: ListOrders :many
SELECT sqlc.embed(orders), CAST(COALESCE(p.provider,'') AS text) AS provider,
       CAST(COALESCE(NOT p.sandbox,false) AS boolean) AS payment_live,
       CAST(CASE WHEN t.sandbox THEN 'sandbox' WHEN NOT t.sandbox THEN 'live' ELSE '' END AS text) AS target_environment
FROM orders
LEFT JOIN payment_sources p ON p.order_id=orders.id
LEFT JOIN entitlements e ON e.subscription_id=orders.target_id AND e.version=1
LEFT JOIN payment_sources t ON t.order_id=e.order_id
WHERE CAST(sqlc.arg(is_admin) AS boolean) OR orders.owner_id=sqlc.arg(owner_id)
ORDER BY orders.created_at DESC;
-- name: OrderPayment :one
SELECT CAST(COALESCE(p.provider,'') AS text) AS provider,
       CAST(COALESCE(NOT p.sandbox,false) AS boolean) AS payment_live,
       CAST(CASE WHEN t.sandbox THEN 'sandbox' WHEN NOT t.sandbox THEN 'live' ELSE '' END AS text) AS target_environment
FROM orders
LEFT JOIN payment_sources p ON p.order_id=orders.id
LEFT JOIN entitlements e ON e.subscription_id=orders.target_id AND e.version=1
LEFT JOIN payment_sources t ON t.order_id=e.order_id
WHERE orders.id=$1;
-- name: AlipayAttempted :one
SELECT EXISTS (SELECT 1 FROM alipay_attempts WHERE order_id=$1);
-- name: StripeAttempted :one
SELECT EXISTS (SELECT 1 FROM stripe_attempts WHERE order_id=$1);
-- name: OwnedOrder :one
SELECT * FROM orders WHERE id=$1 AND owner_id=$2;
-- name: LockOrder :one
SELECT * FROM orders WHERE id=$1 FOR UPDATE;
-- name: FindOrder :one
SELECT * FROM orders WHERE id=$1;
-- name: PreviousRequest :one
SELECT * FROM orders WHERE owner_id=$1 AND request_id=$2;
-- name: CreateOrder :one
INSERT INTO orders(id, owner_id, request_id, kind, plan_id, plan_name, amount_minor, currency, days, quota_bytes, target_id, line_snapshot, xui_delivery)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
ON CONFLICT(owner_id,request_id) DO NOTHING RETURNING *;
-- name: ListSubscriptions :many
SELECT * FROM subscriptions WHERE CAST(sqlc.arg(is_admin) AS boolean) OR owner_id=sqlc.arg(owner_id)
ORDER BY updated_at DESC;
-- name: LockSubscription :one
SELECT * FROM subscriptions WHERE id=$1 FOR UPDATE;
-- name: FindSubscription :one
SELECT * FROM subscriptions WHERE id=$1;
-- name: SubscriptionByLink :one
SELECT s.* FROM subscriptions s JOIN users u ON u.id=s.owner_id
WHERE s.link_hash=$1 AND u.disabled_at IS NULL;
-- name: ActivateSubscription :one
UPDATE subscriptions SET paused=$2, updated_at=CURRENT_TIMESTAMP WHERE id=$1 RETURNING *;
-- name: ApplyIncrease :one
UPDATE subscriptions SET quota_bytes=quota_bytes + CAST(sqlc.arg(increment_bytes) AS bigint),
    expires_at=sqlc.arg(new_expiry), line_snapshot=sqlc.arg(line_snapshot),
    version=version+1,updated_at=CURRENT_TIMESTAMP WHERE id=sqlc.arg(id)
RETURNING *;
-- name: CreateSubscription :one
INSERT INTO subscriptions(id,owner_id,plan_id,plan_name,quota_bytes,line_snapshot,xui_delivery) VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING *;

/*
SubKite  Copyright (C) 2026  zhenmakes
Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
LicenseRef-PerryLink-AGPLNC-1.0).
See LICENSE and NOTICE for the full terms.  No license is granted to
Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.
*/
