-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- name: PublicSite :one
SELECT site_name, logo_url, registration_enabled, ordering_paused, verify_registration, password_recovery FROM site_settings WHERE id = 1;

-- name: SystemSettings :one
SELECT * FROM site_settings WHERE id = 1;

-- name: SaveSettings :one
UPDATE site_settings SET
    site_name = $1, logo_url = $2, registration_enabled = $3,
    smtp_enabled = $4, smtp_host = $5, smtp_port = $6, smtp_tls_mode = $7,
    smtp_username = $8, smtp_from_address = $9, smtp_password = $10,
    ordering_paused = $11, verify_registration = $12, password_recovery = $13, revision = revision + 1
WHERE id = 1 AND revision = $14
RETURNING *;
