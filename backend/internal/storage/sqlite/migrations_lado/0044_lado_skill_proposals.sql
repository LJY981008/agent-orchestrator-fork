-- LADO fork: skill proposals (issue #237, domain/lado_skill_proposal.go).
--
-- lado_skill_proposal_settings holds one project's settings; no row means the
-- defaults, which are off. The ranges are domain.LadoSkillProposalSettings'.
--
-- lado_skill_proposals keeps every proposal. Only a pending one holds its
-- (project_id, target_key): a rejected or approved target can be proposed
-- again once new signals reach the thresholds. outline_json, folders_json,
-- evidence_json and signals_json are the proposal's lists; signals_json holds
-- every signal of the group, so a later run leaves out the signals a decided
-- proposal already used. filing_state is how far an approval got with its
-- issue ('' until approved). task_id is the task the approval made; ON DELETE
-- SET NULL lets DeletePendingLadoTask remove a task whose issue was never
-- confirmed, and the store reads NULL as no task.
--
-- lado_skill_proposal_runs keeps each run with the hash of the groups it
-- judged.
--
-- project_id names projects.id without a foreign key, as the other LADO
-- tables do, so the rows stay when a project goes. No change trigger: the app
-- reads these on demand.

-- +goose Up
CREATE TABLE lado_skill_proposal_settings (
    project_id       TEXT PRIMARY KEY CHECK (project_id <> ''),
    enabled          INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
    window_days      INTEGER NOT NULL DEFAULT 90 CHECK (window_days BETWEEN 30 AND 180),
    min_tasks        INTEGER NOT NULL DEFAULT 4 CHECK (min_tasks BETWEEN 3 AND 20),
    min_reports      INTEGER NOT NULL DEFAULT 3 CHECK (min_reports BETWEEN 2 AND 20),
    min_notes        INTEGER NOT NULL DEFAULT 3 CHECK (min_notes BETWEEN 1 AND 20),
    max_proposals    INTEGER NOT NULL DEFAULT 2 CHECK (max_proposals BETWEEN 1 AND 5),
    interval_hours   INTEGER NOT NULL DEFAULT 24 CHECK (interval_hours BETWEEN 6 AND 720),
    max_runs_per_day INTEGER NOT NULL DEFAULT 2 CHECK (max_runs_per_day BETWEEN 1 AND 6),
    max_input_kib    INTEGER NOT NULL DEFAULT 64 CHECK (max_input_kib BETWEEN 16 AND 256),
    updated_at       TIMESTAMP NOT NULL
);

CREATE TABLE lado_skill_proposals (
    id                TEXT PRIMARY KEY NOT NULL CHECK (id <> ''),
    project_id        TEXT NOT NULL CHECK (project_id <> ''),
    run_id            TEXT NOT NULL DEFAULT '',
    kind              TEXT NOT NULL CHECK (kind IN ('create', 'update')),
    state             TEXT NOT NULL CHECK (state IN ('pending', 'approved', 'rejected', 'stale')),
    target_key        TEXT NOT NULL CHECK (target_key <> ''),
    skill             TEXT NOT NULL CHECK (skill <> ''),
    title             TEXT NOT NULL DEFAULT '',
    feature           TEXT NOT NULL DEFAULT '',
    reason            TEXT NOT NULL DEFAULT '',
    outline_json      TEXT NOT NULL DEFAULT '[]'
        CHECK (json_valid(outline_json) AND json_type(outline_json, '$') = 'array'),
    folders_json      TEXT NOT NULL DEFAULT '[]'
        CHECK (json_valid(folders_json) AND json_type(folders_json, '$') = 'array'),
    evidence_json     TEXT NOT NULL DEFAULT '[]'
        CHECK (json_valid(evidence_json) AND json_type(evidence_json, '$') = 'array'),
    signals_json      TEXT NOT NULL DEFAULT '[]'
        CHECK (json_valid(signals_json) AND json_type(signals_json, '$') = 'array'),
    reject_reason     TEXT NOT NULL DEFAULT '',
    filing_state      TEXT NOT NULL DEFAULT ''
        CHECK (filing_state IN ('', 'filing', 'filed', 'unconfirmed', 'interrupted')),
    task_id           TEXT REFERENCES lado_tasks (id) ON DELETE SET NULL,
    issue_ref         TEXT NOT NULL DEFAULT '',
    plan_requested_at TIMESTAMP,
    plan_attempts     INTEGER NOT NULL DEFAULT 0 CHECK (plan_attempts >= 0),
    plan_error        TEXT NOT NULL DEFAULT '',
    created_at        TIMESTAMP NOT NULL,
    decided_at        TIMESTAMP,
    decided_by        TEXT NOT NULL DEFAULT '',
    CHECK ((state = 'pending') = (decided_at IS NULL)),
    CHECK (state <> 'pending' OR filing_state = '')
);
CREATE UNIQUE INDEX lado_skill_proposals_pending_target
    ON lado_skill_proposals (project_id, target_key)
    WHERE state = 'pending';
CREATE INDEX lado_skill_proposals_by_project ON lado_skill_proposals (project_id, created_at);
CREATE INDEX lado_skill_proposals_by_filing ON lado_skill_proposals (state, filing_state);
CREATE INDEX lado_skill_proposals_by_task ON lado_skill_proposals (task_id);

CREATE TABLE lado_skill_proposal_runs (
    id             TEXT PRIMARY KEY NOT NULL CHECK (id <> ''),
    project_id     TEXT NOT NULL CHECK (project_id <> ''),
    run_trigger    TEXT NOT NULL CHECK (run_trigger IN ('schedule', 'manual')),
    state          TEXT NOT NULL CHECK (state IN ('running', 'done', 'nothing_to_do', 'failed')),
    reason         TEXT NOT NULL DEFAULT '',
    signals_sha256 TEXT NOT NULL DEFAULT '' CHECK (signals_sha256 = '' OR length(signals_sha256) = 64),
    truncated      INTEGER NOT NULL DEFAULT 0 CHECK (truncated IN (0, 1)),
    groups_count   INTEGER NOT NULL DEFAULT 0 CHECK (groups_count >= 0),
    calls          INTEGER NOT NULL DEFAULT 0 CHECK (calls >= 0),
    proposed       INTEGER NOT NULL DEFAULT 0 CHECK (proposed >= 0),
    started_at     TIMESTAMP NOT NULL,
    finished_at    TIMESTAMP,
    CHECK ((state = 'running') = (finished_at IS NULL))
);
CREATE INDEX lado_skill_proposal_runs_by_project ON lado_skill_proposal_runs (project_id, started_at);
CREATE INDEX lado_skill_proposal_runs_by_state ON lado_skill_proposal_runs (state);

-- +goose Down
DROP INDEX lado_skill_proposal_runs_by_state;
DROP INDEX lado_skill_proposal_runs_by_project;
DROP TABLE lado_skill_proposal_runs;
DROP INDEX lado_skill_proposals_by_task;
DROP INDEX lado_skill_proposals_by_filing;
DROP INDEX lado_skill_proposals_by_project;
DROP INDEX lado_skill_proposals_pending_target;
DROP TABLE lado_skill_proposals;
DROP TABLE lado_skill_proposal_settings;
