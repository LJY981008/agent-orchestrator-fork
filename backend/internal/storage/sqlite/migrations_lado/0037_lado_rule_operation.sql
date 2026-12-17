-- LADO fork: rule operating modes and rule outcomes (issue #124,
-- docs/LJY-PRD/HARNESS.md section 6).
--
-- lado_rule_versions.operation is the version's operating mode: observe or
-- enforce. Every version written before it reads as enforce, which is what
-- an empty domain.LadoRuleContent.Operation means, so no hash changes.
--
-- lado_rule_outcomes keeps one row per rule, execution, PR, head and
-- verification item while the rule's validator fails or asks to confirm
-- the item on that head: what an observe rule would have blocked, or what
-- an enforce rule blocked. outcome and code are the verdict before observe
-- changed it. The verification loop recomputes a head every 15 seconds, so
-- the store writes a row only when its outcome, code or summary changes,
-- and keeps created_at and fix_requested. fix_requested turns 0 to 1 once
-- LADO asked the worker to fix the item on the head; the block limit counts
-- only enforce rows that got one. A head whose verdict passes loses its row.
--
-- The change trigger (lado_cdc_rule_outcomes_*, kind lado_rule_outcomes)
-- lives in lado_migrate.go with the other lado_cdc_* triggers.

-- +goose Up
ALTER TABLE lado_rule_versions
    ADD COLUMN operation TEXT NOT NULL DEFAULT 'enforce' CHECK (operation IN ('observe', 'enforce'));

CREATE TABLE lado_rule_outcomes (
    id                   TEXT PRIMARY KEY NOT NULL CHECK (id <> ''),
    rule_id              TEXT NOT NULL REFERENCES lado_rules (id),
    rule_version_id      TEXT NOT NULL REFERENCES lado_rule_versions (id),
    operation            TEXT NOT NULL CHECK (operation IN ('observe', 'enforce')),
    task_id              TEXT NOT NULL REFERENCES lado_tasks (id),
    execution_session_id TEXT NOT NULL REFERENCES lado_executions (session_id),
    pr_url               TEXT NOT NULL DEFAULT '',
    head_sha             TEXT NOT NULL CHECK (head_sha <> ''),
    item_kind            TEXT NOT NULL CHECK (item_kind <> ''),
    outcome              TEXT NOT NULL CHECK (outcome IN ('fail', 'confirm')),
    code                 TEXT NOT NULL DEFAULT '',
    summary              TEXT NOT NULL DEFAULT '',
    fix_requested        INTEGER NOT NULL DEFAULT 0 CHECK (fix_requested IN (0, 1)),
    created_at           TIMESTAMP NOT NULL,
    updated_at           TIMESTAMP NOT NULL,
    UNIQUE (rule_id, execution_session_id, pr_url, head_sha, item_kind)
);
CREATE INDEX lado_rule_outcomes_by_rule
    ON lado_rule_outcomes (rule_id, operation, created_at);
CREATE INDEX lado_rule_outcomes_by_execution
    ON lado_rule_outcomes (execution_session_id, pr_url, rule_id);

-- +goose Down
DROP TABLE lado_rule_outcomes;
ALTER TABLE lado_rule_versions DROP COLUMN operation;
