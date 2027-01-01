-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
-- Preserve every account code, template and outstanding encrypted message.
CREATE TABLE replacement_auth_email_codes (
    recipient_hash text NOT NULL,
    purpose text NOT NULL CHECK (purpose IN ('register','reset','verify')),
    code_hash text NOT NULL,
    expires_at bigint NOT NULL,
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 5),
    PRIMARY KEY (recipient_hash,purpose)
);
INSERT INTO replacement_auth_email_codes(recipient_hash,purpose,code_hash,expires_at,attempts) SELECT recipient_hash,purpose,code_hash,expires_at,attempts FROM auth_email_codes;
DROP TABLE auth_email_codes;
ALTER TABLE replacement_auth_email_codes RENAME TO auth_email_codes;
CREATE INDEX auth_email_codes_expiry ON auth_email_codes(expires_at);

CREATE TABLE replacement_mail_templates (
    kind text NOT NULL PRIMARY KEY CHECK (kind IN ('test','register','reset','verify','expiry','usage','ticket','payment','delivery')),
    subject text NOT NULL,
    body text NOT NULL,
    revision integer NOT NULL CHECK (revision>1)
);
INSERT INTO replacement_mail_templates(kind,subject,body,revision) SELECT kind,subject,body,revision FROM mail_templates;
DROP TABLE mail_templates;
ALTER TABLE replacement_mail_templates RENAME TO mail_templates;

CREATE TABLE replacement_mail_deliveries (
    id text NOT NULL PRIMARY KEY,
    kind text NOT NULL CHECK (kind IN ('test','register','reset','verify','expiry','usage','ticket','payment','delivery')),
    recipient text NOT NULL,
    payload blob,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','sending','sent','failed','cancelled')),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 3),
    error_code text NOT NULL DEFAULT '',
    created_at bigint NOT NULL,
    updated_at bigint NOT NULL,
    expires_at bigint NOT NULL,
    next_at bigint NOT NULL,
    CHECK ((status IN ('pending','sending')) = (payload IS NOT NULL))
);
INSERT INTO replacement_mail_deliveries(id,kind,recipient,payload,status,attempts,error_code,created_at,updated_at,expires_at,next_at) SELECT id,kind,recipient,payload,status,attempts,error_code,created_at,updated_at,expires_at,next_at FROM mail_deliveries;
DROP TABLE mail_deliveries;
ALTER TABLE replacement_mail_deliveries RENAME TO mail_deliveries;
CREATE INDEX mail_due ON mail_deliveries(next_at) WHERE status IN ('pending','sending');
CREATE INDEX mail_history ON mail_deliveries(created_at DESC,id DESC);

CREATE TABLE notification_preferences (
    owner_id text NOT NULL PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    revision integer NOT NULL DEFAULT 2 CHECK (revision>=2),
    expiry_inbox boolean NOT NULL DEFAULT true,
    expiry_email boolean NOT NULL DEFAULT false,
    usage_inbox boolean NOT NULL DEFAULT true,
    usage_email boolean NOT NULL DEFAULT false,
    ticket_inbox boolean NOT NULL DEFAULT true,
    ticket_email boolean NOT NULL DEFAULT false,
    payment_inbox boolean NOT NULL DEFAULT true,
    payment_email boolean NOT NULL DEFAULT false,
    delivery_inbox boolean NOT NULL DEFAULT true,
    delivery_email boolean NOT NULL DEFAULT false
);

-- The event and its inbox copy commit with the business action. The worker
-- claims only opted-in email. Terminal events remain as idempotency keys.
CREATE TABLE reminder_events (
    id text NOT NULL PRIMARY KEY,
    owner_id text NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind text NOT NULL,
    resource_id text NOT NULL,
    boundary text NOT NULL,
    target_expiry timestamp,
    mail_pending boolean NOT NULL DEFAULT false,
    recipient_hash text NOT NULL DEFAULT '',
    created_at bigint NOT NULL,
    expires_at bigint NOT NULL,
    UNIQUE(owner_id,kind,resource_id,boundary)
);
CREATE INDEX reminder_events_mail ON reminder_events(created_at,id) WHERE mail_pending;
CREATE INDEX subscriptions_expiry_scan ON subscriptions(expires_at,id) WHERE NOT paused AND delivered_version=version;

-- +goose Down
CREATE TEMP TABLE notification_preferences_guard (
    compatible integer CONSTRAINT restore_pre_reminders_backup CHECK(compatible=1)
);
INSERT INTO notification_preferences_guard(compatible)
SELECT 0 WHERE EXISTS (SELECT 1 FROM notification_preferences)
    OR EXISTS (SELECT 1 FROM reminder_events)
    OR EXISTS (SELECT 1 FROM auth_email_codes WHERE purpose='verify')
    OR EXISTS (SELECT 1 FROM mail_templates WHERE kind NOT IN ('test','register','reset'))
    OR EXISTS (SELECT 1 FROM mail_deliveries WHERE kind NOT IN ('test','register','reset'));
DROP TABLE notification_preferences_guard;
DROP INDEX subscriptions_expiry_scan;
DROP TABLE reminder_events;
DROP TABLE notification_preferences;

CREATE TABLE replacement_auth_email_codes (
    recipient_hash text NOT NULL,
    purpose text NOT NULL CHECK (purpose IN ('register','reset')),
    code_hash text NOT NULL,
    expires_at bigint NOT NULL,
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 5),
    PRIMARY KEY (recipient_hash,purpose)
);
INSERT INTO replacement_auth_email_codes(recipient_hash,purpose,code_hash,expires_at,attempts) SELECT recipient_hash,purpose,code_hash,expires_at,attempts FROM auth_email_codes;
DROP TABLE auth_email_codes;
ALTER TABLE replacement_auth_email_codes RENAME TO auth_email_codes;
CREATE INDEX auth_email_codes_expiry ON auth_email_codes(expires_at);

CREATE TABLE replacement_mail_templates (
    kind text NOT NULL PRIMARY KEY CHECK (kind IN ('test','register','reset')),
    subject text NOT NULL,
    body text NOT NULL,
    revision integer NOT NULL CHECK (revision>1)
);
INSERT INTO replacement_mail_templates(kind,subject,body,revision) SELECT kind,subject,body,revision FROM mail_templates;
DROP TABLE mail_templates;
ALTER TABLE replacement_mail_templates RENAME TO mail_templates;

CREATE TABLE replacement_mail_deliveries (
    id text NOT NULL PRIMARY KEY,
    kind text NOT NULL CHECK (kind IN ('test','register','reset')),
    recipient text NOT NULL,
    payload blob,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','sending','sent','failed','cancelled')),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 3),
    error_code text NOT NULL DEFAULT '',
    created_at bigint NOT NULL,
    updated_at bigint NOT NULL,
    expires_at bigint NOT NULL,
    next_at bigint NOT NULL,
    CHECK ((status IN ('pending','sending')) = (payload IS NOT NULL))
);
INSERT INTO replacement_mail_deliveries(id,kind,recipient,payload,status,attempts,error_code,created_at,updated_at,expires_at,next_at) SELECT id,kind,recipient,payload,status,attempts,error_code,created_at,updated_at,expires_at,next_at FROM mail_deliveries;
DROP TABLE mail_deliveries;
ALTER TABLE replacement_mail_deliveries RENAME TO mail_deliveries;
CREATE INDEX mail_due ON mail_deliveries(next_at) WHERE status IN ('pending','sending');
CREATE INDEX mail_history ON mail_deliveries(created_at DESC,id DESC);
