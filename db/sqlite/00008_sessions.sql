-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
-- Rebuild to give existing and future sessions independent random IDs.
CREATE TABLE sessions_with_devices (
    token_hash blob PRIMARY KEY NOT NULL CHECK (length(token_hash) = 32),
    user_id text NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP,
    public_id text NOT NULL DEFAULT (lower(hex(randomblob(16)))) CHECK (length(public_id)=32),
    device text NOT NULL DEFAULT '未知设备',
    expires_at timestamp NOT NULL CHECK (expires_at > created_at)
);
INSERT INTO sessions_with_devices(token_hash,user_id,created_at,expires_at)
SELECT token_hash,user_id,created_at,expires_at FROM auth_sessions;
DROP TRIGGER revoke_sessions_on_account_change;
DROP TABLE auth_sessions;
ALTER TABLE sessions_with_devices RENAME TO auth_sessions;
CREATE UNIQUE INDEX auth_sessions_public_id ON auth_sessions(public_id);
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
DROP INDEX auth_sessions_public_id;
ALTER TABLE auth_sessions DROP COLUMN public_id;
ALTER TABLE auth_sessions DROP COLUMN device;
