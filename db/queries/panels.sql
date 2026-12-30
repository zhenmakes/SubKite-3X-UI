-- name: Panels :many
SELECT * FROM managed_panels ORDER BY name, id;

-- name: GetPanel :one
SELECT * FROM managed_panels WHERE id = $1;

-- name: InsertPanel :one
INSERT INTO managed_panels(id,name,origin,has_base_path,credentials,enabled)
VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (name) DO NOTHING RETURNING *;

-- name: EditPanel :one
UPDATE managed_panels SET name=$1, origin=$2, has_base_path=$3, credentials=$4, enabled=$5,
    check_status=$6, checked_at=$7, latency_ms=$8, snapshot=$9, inventory_summary=$10, revision=revision+1
WHERE id=$11 AND revision=$12 RETURNING *;

-- name: RecordPanelCheck :one
UPDATE managed_panels SET check_status=$1, checked_at=$2, latency_ms=$3, snapshot=$4, revision=revision+1
WHERE id=$5 AND revision=$6 AND enabled RETURNING *;

-- name: RecordPanelSync :one
UPDATE managed_panels SET inventory_summary=$1, revision=revision+1
WHERE id=$2 AND revision=$3 AND enabled RETURNING *;

-- name: PutPanelResources :exec
INSERT INTO panel_inventories(panel_id, resources) VALUES ($1,$2)
ON CONFLICT(panel_id) DO UPDATE SET resources=excluded.resources;

-- name: ClearPanelResources :exec
DELETE FROM panel_inventories WHERE panel_id=$1;

-- name: GetPanelResources :one
SELECT p.enabled, p.revision, p.inventory_summary, i.resources
FROM managed_panels p LEFT JOIN panel_inventories i ON i.panel_id=p.id
WHERE p.id=$1;

-- name: RemovePanel :execrows
DELETE FROM managed_panels WHERE id=$1 AND revision=$2;

/*
SubKite  Copyright (C) 2026  zhenmakes
Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
LicenseRef-PerryLink-AGPLNC-1.0).
See LICENSE and NOTICE for the full terms.  No license is granted to
Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.
*/
