-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
ALTER TABLE site_settings ADD COLUMN verify_registration boolean NOT NULL DEFAULT false CHECK (NOT verify_registration OR smtp_enabled);
ALTER TABLE site_settings ADD COLUMN password_recovery boolean NOT NULL DEFAULT false CHECK (NOT password_recovery OR smtp_enabled);

CREATE TABLE auth_email_codes (
    recipient_hash text NOT NULL,
    purpose text NOT NULL CHECK (purpose IN ('register','reset')),
    code_hash text NOT NULL,
    expires_at bigint NOT NULL,
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 5),
    PRIMARY KEY (recipient_hash,purpose)
);
CREATE INDEX auth_email_codes_expiry ON auth_email_codes(expires_at);
CREATE TABLE auth_mail_limits (
    bucket text NOT NULL PRIMARY KEY,
    expires_at bigint NOT NULL,
    hits integer NOT NULL CHECK (hits>0)
);
CREATE INDEX auth_mail_limits_expiry ON auth_mail_limits(expires_at);

CREATE TABLE mail_templates (
    kind text NOT NULL PRIMARY KEY CHECK (kind IN ('test','register','reset')),
    subject text NOT NULL,
    body text NOT NULL,
    revision integer NOT NULL CHECK (revision>1)
);
-- Encrypted content only while queued. Terminal rows contain masked metadata.
CREATE TABLE mail_deliveries (
    id text NOT NULL PRIMARY KEY,
    kind text NOT NULL CHECK (kind IN ('test','register','reset')),
    recipient text NOT NULL,
    payload bytea,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','sending','sent','failed','cancelled')),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 3),
    error_code text NOT NULL DEFAULT '',
    created_at bigint NOT NULL,
    updated_at bigint NOT NULL,
    expires_at bigint NOT NULL,
    next_at bigint NOT NULL,
    CHECK ((status IN ('pending','sending')) = (payload IS NOT NULL))
);
CREATE INDEX mail_due ON mail_deliveries(next_at) WHERE status IN ('pending','sending');
CREATE INDEX mail_history ON mail_deliveries(created_at DESC,id DESC);

-- +goose Down
CREATE TEMP TABLE account_mail_guard (
    compatible integer CONSTRAINT restore_pre_account_mail_backup CHECK(compatible=1)
);
INSERT INTO account_mail_guard(compatible)
SELECT 0 WHERE EXISTS (SELECT 1 FROM site_settings WHERE verify_registration OR password_recovery)
    OR EXISTS (SELECT 1 FROM mail_templates)
    OR EXISTS (SELECT 1 FROM mail_deliveries)
    OR EXISTS (SELECT 1 FROM auth_email_codes);
DROP TABLE account_mail_guard;
DROP TABLE mail_deliveries;
DROP TABLE mail_templates;
DROP TABLE auth_mail_limits;
DROP TABLE auth_email_codes;
ALTER TABLE site_settings DROP COLUMN password_recovery;
ALTER TABLE site_settings DROP COLUMN verify_registration;
