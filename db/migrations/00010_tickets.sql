-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
CREATE TABLE tickets (
    id text PRIMARY KEY NOT NULL,
    owner_id uuid NOT NULL REFERENCES users(id),
    subject text NOT NULL CHECK (length(subject) BETWEEN 2 AND 80),
    resource_type text NOT NULL CHECK (resource_type IN ('none','order','subscription')),
    resource_id text NOT NULL,
    status text NOT NULL CHECK (status IN ('waiting_staff','waiting_user','closed')),
    revision integer NOT NULL DEFAULT 1 CHECK (revision>0),
    latest_id bigint NOT NULL DEFAULT 0 CHECK (latest_id>=0),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK ((resource_type='none')=(resource_id=''))
);
CREATE INDEX tickets_owner ON tickets(owner_id,latest_id DESC);
CREATE INDEX tickets_owner_status ON tickets(owner_id,status,latest_id DESC);
CREATE INDEX tickets_all ON tickets(latest_id DESC);
CREATE INDEX tickets_queue ON tickets(status,latest_id DESC);

CREATE TABLE ticket_messages (
    id bigserial PRIMARY KEY,
    ticket_id text NOT NULL REFERENCES tickets(id),
    actor_id uuid NOT NULL REFERENCES users(id),
    staff boolean NOT NULL,
    kind text NOT NULL CHECK (kind IN ('created','replied','closed')),
    body text NOT NULL CHECK (length(body) BETWEEN 2 AND 2000),
    request_id text NOT NULL CHECK (length(request_id) BETWEEN 8 AND 128),
    revision integer NOT NULL CHECK (revision>0),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(actor_id,request_id),
    UNIQUE(ticket_id,revision)
);

-- +goose Down
DROP TABLE ticket_messages;
DROP TABLE tickets;
