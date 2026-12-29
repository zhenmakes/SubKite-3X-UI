-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
CREATE TABLE plans (
    id text NOT NULL PRIMARY KEY,
    name text NOT NULL,
    price_minor bigint NOT NULL CHECK (price_minor > 0),
    currency text NOT NULL,
    days integer NOT NULL CHECK (days BETWEEN 1 AND 3660),
    quota_bytes bigint NOT NULL CHECK (quota_bytes > 0),
    topup_minor bigint NOT NULL CHECK (topup_minor > 0),
    topup_bytes bigint NOT NULL CHECK (topup_bytes > 0),
    active boolean NOT NULL DEFAULT true CHECK (active IN (0,1)),
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0)
);
-- Local catalog. The identifier denotes a published price version.
INSERT INTO plans VALUES ('duo', '双线畅享',1900,'CNY',30,107374182400,500,21474836480,true,1);

CREATE TABLE subscriptions (
    id text NOT NULL PRIMARY KEY,
    owner_id text NOT NULL REFERENCES users(id),
    plan_id text NOT NULL REFERENCES plans(id),
    plan_name text NOT NULL,
    quota_bytes bigint NOT NULL CHECK (quota_bytes > 0),
    used_bytes bigint NOT NULL DEFAULT 0 CHECK (used_bytes >= 0),
    expires_at timestamp,
    version integer NOT NULL DEFAULT 1 CHECK (version > 0),
    delivered_version integer NOT NULL DEFAULT 0 CHECK (delivered_version BETWEEN 0 AND version),
    paused boolean NOT NULL DEFAULT false CHECK (paused IN (0,1)),
    link_hash blob UNIQUE CHECK (length(link_hash) = 32),
    jp text NOT NULL DEFAULT 'pending' CHECK (jp IN ('pending','failed','ready')),
    us text NOT NULL DEFAULT 'pending' CHECK (us IN ('pending','failed','ready')),
    updated_at timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (id,owner_id)
);
CREATE INDEX subs_owner ON subscriptions(owner_id,updated_at DESC);

CREATE TABLE orders (
    id text NOT NULL PRIMARY KEY,
    owner_id text NOT NULL REFERENCES users(id),
    request_id text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('purchase','renew','topup')),
    plan_id text NOT NULL REFERENCES plans(id),
    plan_name text NOT NULL,
    amount_minor bigint NOT NULL CHECK (amount_minor > 0),
    currency text NOT NULL,
    days integer NOT NULL CHECK (days BETWEEN 0 AND 3660),
    quota_bytes bigint NOT NULL CHECK (quota_bytes > 0),
    target_id text NOT NULL DEFAULT '',
    subscription_id text,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN
        ('pending','cancelled','expired','processing','partial','failed','delivered','review')),
    jp text NOT NULL DEFAULT 'pending' CHECK (jp IN ('pending','failed','ready')),
    us text NOT NULL DEFAULT 'pending' CHECK (us IN ('pending','failed','ready')),
    created_at timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP,
    pay_before timestamp NOT NULL DEFAULT (datetime('now','+15 minutes')),
    paid_at timestamp,
    FOREIGN KEY (subscription_id,owner_id) REFERENCES subscriptions(id,owner_id),
    UNIQUE (owner_id,request_id)
);
CREATE INDEX orders_owner ON orders(owner_id,created_at DESC);
CREATE TABLE payment_events (
    transaction_id text NOT NULL PRIMARY KEY,
    order_id text NOT NULL REFERENCES orders(id),
    amount_minor bigint NOT NULL,
    currency text NOT NULL,
    result text NOT NULL CHECK(result IN ('applied','review')),
    created_at timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE UNIQUE INDEX single_credit ON payment_events(order_id) WHERE result='applied';
CREATE TABLE entitlements (
    order_id text NOT NULL PRIMARY KEY REFERENCES orders(id),
    subscription_id text NOT NULL REFERENCES subscriptions(id),
    version integer NOT NULL,
    quota_bytes bigint NOT NULL,
    expires_at timestamp,
    created_at timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (subscription_id,version)
);
CREATE TABLE delivery_tasks (
    order_id text NOT NULL PRIMARY KEY REFERENCES entitlements(order_id),
    attempt integer NOT NULL DEFAULT 0,
    next_run timestamp,
    completed_at timestamp
);
CREATE TABLE audit_log (
    id integer PRIMARY KEY,
    actor_id text REFERENCES users(id),
    subject text NOT NULL,
    action text NOT NULL,
    detail text NOT NULL DEFAULT '',
    created_at timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX audit_subject ON audit_log(subject,id);

-- Persist the local panel simulator separately. It never stores production identities.
CREATE TABLE demo_bindings (
    subscriber text NOT NULL,
    line text NOT NULL CHECK(line IN ('JP','US')),
    version integer NOT NULL,
    quota_bytes bigint NOT NULL,
    expires_at timestamp,
    PRIMARY KEY(subscriber,line)
);
-- +goose Down
DROP TABLE demo_bindings;
DROP TABLE audit_log;
DROP TABLE delivery_tasks;
DROP TABLE entitlements;
DROP TABLE payment_events;
DROP TABLE orders;
DROP TABLE subscriptions;
DROP TABLE plans;
