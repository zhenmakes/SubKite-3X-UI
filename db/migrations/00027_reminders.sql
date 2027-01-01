-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
-- Preserve every account code, template and outstanding encrypted message.
ALTER TABLE auth_email_codes DROP CONSTRAINT auth_email_codes_purpose_check;
ALTER TABLE auth_email_codes ADD CONSTRAINT auth_email_codes_purpose_check CHECK (purpose IN ('register','reset','verify'));
ALTER TABLE mail_templates DROP CONSTRAINT mail_templates_kind_check;
ALTER TABLE mail_templates ADD CONSTRAINT mail_templates_kind_check CHECK (kind IN ('test','register','reset','verify','expiry','usage','ticket','payment','delivery'));
ALTER TABLE mail_deliveries DROP CONSTRAINT mail_deliveries_kind_check;
ALTER TABLE mail_deliveries ADD CONSTRAINT mail_deliveries_kind_check CHECK (kind IN ('test','register','reset','verify','expiry','usage','ticket','payment','delivery'));

CREATE TABLE notification_preferences (
    owner_id uuid NOT NULL PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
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
    owner_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind text NOT NULL,
    resource_id text NOT NULL,
    boundary text NOT NULL,
    target_expiry timestamptz,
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

ALTER TABLE auth_email_codes DROP CONSTRAINT auth_email_codes_purpose_check;
ALTER TABLE auth_email_codes ADD CONSTRAINT auth_email_codes_purpose_check CHECK (purpose IN ('register','reset'));
ALTER TABLE mail_templates DROP CONSTRAINT mail_templates_kind_check;
ALTER TABLE mail_templates ADD CONSTRAINT mail_templates_kind_check CHECK (kind IN ('test','register','reset'));
ALTER TABLE mail_deliveries DROP CONSTRAINT mail_deliveries_kind_check;
ALTER TABLE mail_deliveries ADD CONSTRAINT mail_deliveries_kind_check CHECK (kind IN ('test','register','reset'));
