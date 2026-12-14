-- LADO fork: worker access for AO automations in projects in LADO mode and the
-- report LADO closed each automation run with (issue #164).
--
-- lado_automation_access.access also takes 'worker'
-- (domain.LadoAutomationWorker). SQLite cannot change a CHECK constraint, so
-- the table is built again with the same rows.
--
-- lado_automation_launches.access is the access a session started with, so a
-- later change of the automation's access does not change how a running
-- session is treated. Launches recorded before this migration were read-only.
--
-- lado_automation_run_reports keeps, once per run, the done, stuck or
-- needs_input report LADO closed an automation run with
-- (domain.LadoAutomationRunReport). run_id, automation_id, session_id and
-- report_id refer to AO's tables without a FOREIGN KEY or change trigger, like
-- 0026's tables.

-- +goose Up
CREATE TABLE lado_automation_access_new (
    automation_id TEXT PRIMARY KEY NOT NULL CHECK (automation_id <> ''),
    access        TEXT NOT NULL DEFAULT 'read_only' CHECK (access IN ('read_only', 'worker', 'writes')),
    allowances    TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(allowances) AND json_type(allowances) = 'array'),
    updated_at    TIMESTAMP NOT NULL
);
INSERT INTO lado_automation_access_new (automation_id, access, allowances, updated_at)
SELECT automation_id, access, allowances, updated_at FROM lado_automation_access;
DROP TABLE lado_automation_access;
ALTER TABLE lado_automation_access_new RENAME TO lado_automation_access;

ALTER TABLE lado_automation_launches
    ADD COLUMN access TEXT NOT NULL DEFAULT 'read_only' CHECK (access IN ('read_only', 'worker'));

CREATE TABLE lado_automation_run_reports (
    run_id        TEXT PRIMARY KEY NOT NULL CHECK (run_id <> ''),
    automation_id TEXT NOT NULL CHECK (automation_id <> ''),
    session_id    TEXT NOT NULL CHECK (session_id <> ''),
    report_id     TEXT NOT NULL CHECK (report_id <> ''),
    state         TEXT NOT NULL CHECK (state IN ('done', 'stuck', 'needs_input')),
    note          TEXT NOT NULL DEFAULT '',
    reported_at   TIMESTAMP NOT NULL,
    settled_at    TIMESTAMP NOT NULL
);
CREATE INDEX lado_automation_run_reports_automation
    ON lado_automation_run_reports (automation_id, settled_at);

-- +goose Down
DROP TABLE lado_automation_run_reports;

ALTER TABLE lado_automation_launches DROP COLUMN access;

CREATE TABLE lado_automation_access_old (
    automation_id TEXT PRIMARY KEY NOT NULL CHECK (automation_id <> ''),
    access        TEXT NOT NULL DEFAULT 'read_only' CHECK (access IN ('read_only', 'writes')),
    allowances    TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(allowances) AND json_type(allowances) = 'array'),
    updated_at    TIMESTAMP NOT NULL
);
INSERT INTO lado_automation_access_old (automation_id, access, allowances, updated_at)
SELECT automation_id, CASE WHEN access = 'worker' THEN 'read_only' ELSE access END, allowances, updated_at
FROM lado_automation_access;
DROP TABLE lado_automation_access;
ALTER TABLE lado_automation_access_old RENAME TO lado_automation_access;
