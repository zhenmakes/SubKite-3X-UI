-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
CREATE TABLE users (
    id text PRIMARY KEY NOT NULL,
    email text NOT NULL UNIQUE CHECK (email = lower(trim(email)) AND length(CAST(email AS blob)) BETWEEN 3 AND 254),
    password_hash text NOT NULL,
    role text NOT NULL DEFAULT 'user' CHECK (role IN ('user', 'admin')),
    created_at timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP,
    email_verified_at timestamp,
    disabled_at timestamp
);
CREATE TABLE auth_sessions (
    token_hash blob PRIMARY KEY NOT NULL CHECK (length(token_hash) = 32),
    user_id text NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP,
    expires_at timestamp NOT NULL CHECK (expires_at > created_at)
);
CREATE INDEX auth_sessions_by_user ON auth_sessions (user_id);
CREATE INDEX auth_sessions_by_expiry ON auth_sessions (expires_at);

-- +goose StatementBegin
CREATE TRIGGER revoke_sessions_on_account_change
AFTER UPDATE OF disabled_at, password_hash, role ON users
FOR EACH ROW WHEN NEW.disabled_at IS NOT OLD.disabled_at OR
    NEW.password_hash IS NOT OLD.password_hash OR NEW.role IS NOT OLD.role
BEGIN
    DELETE FROM auth_sessions WHERE user_id = NEW.id;
END;
-- +goose StatementEnd

-- +goose Down
DROP TABLE auth_sessions;
DROP TABLE users;
