-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
-- Existing customers keep their user sessions. Access to staff tools
-- requires a fresh login, including for customers with a support grant.
ALTER TABLE auth_sessions ADD COLUMN scope text NOT NULL DEFAULT 'user'
    CHECK (scope IN ('user','staff'));
DELETE FROM auth_sessions WHERE user_id IN (SELECT id FROM users WHERE role='admin');

-- +goose Down
-- An older server cannot distinguish customer and staff authority.
DELETE FROM auth_sessions WHERE scope='staff'
    OR user_id IN (SELECT id FROM users WHERE support_enabled);
ALTER TABLE auth_sessions DROP COLUMN scope;
