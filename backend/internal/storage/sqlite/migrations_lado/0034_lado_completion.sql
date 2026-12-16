-- LADO fork: the completion check (issue #122, domain.LadoCompletionCheck,
-- docs/LJY-PRD/adr/0016-completion-check.md).
--
-- lado_completion_checks keeps one row per done report of an execution: the
-- facts the daemon recorded when the check started (the heads by repository
-- folder, the uncommitted paths, the conditions, all JSON), the mode fixed
-- then (observe or enforce), the judge sessions and the verdict. An
-- execution and a report have at most one check. An escalated check names
-- its escalation, and keeps it once accepted. judge_sessions lists every
-- judge attempt's session, judge_session_id the newest. No change trigger:
-- the app reads the checks on request.
--
-- lado_completion_settings is one row for every project (id = 1), inserted
-- here with the defaults: observe, parts off, 5 checks, mode_since now, so
-- done reports before this migration are never judged. A row of its own,
-- not columns of lado_dispatch_settings, so a later default change does not
-- touch the dispatch settings.
--
-- lado_stage_agents is rebuilt, its rows copied, so its stage check takes
-- the completion judge's stage. The down migration rebuilds it with the old
-- check and copies every row but those of the completion stage.

-- +goose Up
CREATE TABLE lado_completion_checks (
    id                   TEXT PRIMARY KEY NOT NULL CHECK (id <> ''),
    task_id              TEXT NOT NULL REFERENCES lado_tasks (id),
    execution_session_id TEXT NOT NULL REFERENCES lado_executions (session_id),
    report_id            TEXT NOT NULL CHECK (report_id <> ''),
    reported_at          TIMESTAMP NOT NULL,
    mode                 TEXT NOT NULL CHECK (mode IN ('observe', 'enforce')),
    role                 TEXT NOT NULL DEFAULT '' CHECK (role IN ('', 'part', 'integration')),
    part_id              TEXT NOT NULL DEFAULT '',
    heads_json           TEXT NOT NULL CHECK (json_valid(heads_json) AND json_type(heads_json) = 'object'),
    dirty_json           TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(dirty_json) AND json_type(dirty_json) = 'array'),
    conditions_json      TEXT NOT NULL CHECK (json_valid(conditions_json) AND json_type(conditions_json) = 'array'),
    state                TEXT NOT NULL CHECK (state IN ('waiting', 'judging', 'complete', 'incomplete', 'judge_failed', 'escalated', 'accepted')),
    result               TEXT NOT NULL DEFAULT '' CHECK (result IN ('', 'complete', 'incomplete')),
    summary              TEXT NOT NULL DEFAULT '',
    missing_json         TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(missing_json) AND json_type(missing_json) = 'array'),
    escalation           TEXT NOT NULL DEFAULT '' CHECK (escalation IN ('', 'same_reason', 'max_checks', 'judge_failed')),
    judge_session_id     TEXT NOT NULL DEFAULT '',
    judge_sessions_json  TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(judge_sessions_json) AND json_type(judge_sessions_json) = 'array'),
    judge_model          TEXT NOT NULL DEFAULT '',
    judge_effort         TEXT NOT NULL DEFAULT '',
    judge_attempts       INTEGER NOT NULL DEFAULT 0 CHECK (judge_attempts >= 0),
    rating               TEXT NOT NULL DEFAULT '' CHECK (rating IN ('', 'agree', 'disagree')),
    created_at           TIMESTAMP NOT NULL,
    started_at           TIMESTAMP,
    judged_at            TIMESTAMP,
    rated_at             TIMESTAMP,
    UNIQUE (execution_session_id, report_id),
    CHECK ((state = 'escalated' AND escalation <> '') OR (state <> 'escalated' AND (escalation = '' OR state = 'accepted'))),
    CHECK (role = 'part' OR part_id = '')
);
CREATE INDEX lado_completion_checks_by_task ON lado_completion_checks (task_id, created_at);
CREATE INDEX lado_completion_checks_by_session ON lado_completion_checks (execution_session_id, created_at);
CREATE INDEX lado_completion_checks_by_time ON lado_completion_checks (created_at);
CREATE INDEX lado_completion_checks_open ON lado_completion_checks (state, created_at)
    WHERE state IN ('waiting', 'judging');

CREATE TABLE lado_completion_settings (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    mode       TEXT NOT NULL CHECK (mode IN ('off', 'observe', 'enforce')),
    parts      INTEGER NOT NULL CHECK (parts IN (0, 1)),
    max_checks INTEGER NOT NULL CHECK (max_checks BETWEEN 1 AND 10),
    mode_since TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
);
INSERT INTO lado_completion_settings (id, mode, parts, max_checks, mode_since, updated_at)
VALUES (1, 'observe', 0, 5, datetime('now'), datetime('now'));

CREATE TABLE lado_stage_agents_new (
    project_id TEXT NOT NULL,
    stage      TEXT NOT NULL CHECK (stage IN ('plan', 'critic', 'execution', 'integration', 'resolve', 'completion')),
    harness    TEXT NOT NULL CHECK (harness <> ''),
    model      TEXT NOT NULL CHECK (model <> ''),
    effort     TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMP NOT NULL,
    PRIMARY KEY (project_id, stage)
);
INSERT INTO lado_stage_agents_new (project_id, stage, harness, model, effort, updated_at)
SELECT project_id, stage, harness, model, effort, updated_at FROM lado_stage_agents;
DROP TABLE lado_stage_agents;
ALTER TABLE lado_stage_agents_new RENAME TO lado_stage_agents;

-- +goose Down
CREATE TABLE lado_stage_agents_old (
    project_id TEXT NOT NULL,
    stage      TEXT NOT NULL CHECK (stage IN ('plan', 'critic', 'execution', 'integration', 'resolve')),
    harness    TEXT NOT NULL CHECK (harness <> ''),
    model      TEXT NOT NULL CHECK (model <> ''),
    effort     TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMP NOT NULL,
    PRIMARY KEY (project_id, stage)
);
INSERT INTO lado_stage_agents_old (project_id, stage, harness, model, effort, updated_at)
SELECT project_id, stage, harness, model, effort, updated_at FROM lado_stage_agents
WHERE stage <> 'completion';
DROP TABLE lado_stage_agents;
ALTER TABLE lado_stage_agents_old RENAME TO lado_stage_agents;

DROP TABLE lado_completion_settings;
DROP TABLE lado_completion_checks;
