-- SubKite  Copyright (C) 2026  zhenmakes
-- Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
-- LicenseRef-PerryLink-AGPLNC-1.0).
-- See LICENSE and NOTICE for the full terms.  No license is granted to
-- Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

-- +goose Up
CREATE TABLE service_lines (
    code text PRIMARY KEY NOT NULL CHECK (length(code) BETWEEN 2 AND 24),
    name text NOT NULL UNIQUE CHECK (length(name) BETWEEN 1 AND 48),
    enabled boolean NOT NULL DEFAULT true,
    panel_id text REFERENCES managed_panels(id) ON DELETE RESTRICT,
    inbound_id integer,
    revision integer NOT NULL DEFAULT 1 CHECK (revision > 0),
    CHECK ((panel_id IS NULL AND inbound_id IS NULL) OR
        (panel_id IS NOT NULL AND inbound_id IS NOT NULL AND inbound_id > 0)),
    UNIQUE (panel_id,inbound_id)
);
INSERT INTO service_lines(code,name) VALUES ('JP','日本'),('US','美国');

CREATE TABLE plan_lines (
    plan_id text NOT NULL REFERENCES plans(id) ON DELETE CASCADE,
    line_code text NOT NULL REFERENCES service_lines(code) ON DELETE RESTRICT,
    position integer NOT NULL CHECK (position BETWEEN 1 AND 16),
    PRIMARY KEY (plan_id,line_code),
    UNIQUE (plan_id,position)
);
CREATE INDEX plan_lines_code ON plan_lines(line_code);
INSERT INTO plan_lines(plan_id,line_code,position) SELECT id,'JP',1 FROM plans;
INSERT INTO plan_lines(plan_id,line_code,position) SELECT id,'US',2 FROM plans;

-- Keep the original status columns for upgrades. New writes use an immutable
-- choice of lines per order and subscription, with progress per entry.
ALTER TABLE orders ADD COLUMN line_snapshot text NOT NULL DEFAULT '';
ALTER TABLE subscriptions ADD COLUMN line_snapshot text NOT NULL DEFAULT '';
UPDATE orders SET line_snapshot =
    '[{"code":"JP","name":"日本","status":"' || jp || '"},{"code":"US","name":"美国","status":"' || us || '"}]';
UPDATE subscriptions SET line_snapshot =
    '[{"code":"JP","name":"日本","status":"' || jp || '"},{"code":"US","name":"美国","status":"' || us || '"}]';

CREATE TABLE expanded_bindings (
    subscriber text NOT NULL,
    line text NOT NULL,
    version integer NOT NULL,
    quota_bytes bigint NOT NULL,
    expires_at timestamp,
    PRIMARY KEY(subscriber,line)
);
INSERT INTO expanded_bindings SELECT subscriber,line,version,quota_bytes,expires_at FROM demo_bindings;
DROP TABLE demo_bindings;
ALTER TABLE expanded_bindings RENAME TO demo_bindings;

-- +goose Down
-- Only allow a downgrade if every line and snapshot still matches the
-- original columns. Otherwise restore the backup taken before upgrading.
CREATE TEMP TABLE subkite_lines_restore_backup (
    compatible integer CONSTRAINT restore_pre_lines_backup CHECK (compatible=1)
);
INSERT INTO subkite_lines_restore_backup(compatible)
SELECT 0 WHERE
    (SELECT COUNT(*) FROM service_lines)<>2 OR
    (SELECT COUNT(*) FROM service_lines WHERE ((code='JP' AND name='日本') OR (code='US' AND name='美国'))
        AND enabled AND revision=1 AND panel_id IS NULL AND inbound_id IS NULL)<>2 OR
    (SELECT COUNT(*) FROM plan_lines WHERE (position=1 AND line_code='JP') OR (position=2 AND line_code='US'))
        <>2*(SELECT COUNT(*) FROM plans) OR
    EXISTS (SELECT 1 FROM demo_bindings WHERE line NOT IN ('JP','US')) OR
    EXISTS (SELECT 1 FROM orders WHERE line_snapshot<>
        '[{"code":"JP","name":"日本","status":"' || jp || '"},{"code":"US","name":"美国","status":"' || us || '"}]') OR
    EXISTS (SELECT 1 FROM subscriptions WHERE line_snapshot<>
        '[{"code":"JP","name":"日本","status":"' || jp || '"},{"code":"US","name":"美国","status":"' || us || '"}]');
DROP TABLE subkite_lines_restore_backup;
CREATE TABLE original_bindings (
    subscriber text NOT NULL,
    line text NOT NULL CHECK(line IN ('JP','US')),
    version integer NOT NULL,
    quota_bytes bigint NOT NULL,
    expires_at timestamp,
    PRIMARY KEY(subscriber,line)
);
INSERT INTO original_bindings SELECT subscriber,line,version,quota_bytes,expires_at FROM demo_bindings;
DROP TABLE demo_bindings;
ALTER TABLE original_bindings RENAME TO demo_bindings;

ALTER TABLE orders DROP COLUMN line_snapshot;
ALTER TABLE subscriptions DROP COLUMN line_snapshot;
DROP TABLE plan_lines;
DROP TABLE service_lines;
