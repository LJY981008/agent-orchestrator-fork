-- LADO fork: self-watch (issue #170).
--
-- lado_self_watch_settings holds a project's self-watch settings. At most
-- one project has it on: the partial unique index over enabled allows one
-- row with enabled = 1. sources_json and redact_terms_json are the settings'
-- lists; cursors_json maps each probed source to the time LADO read it up to,
-- and only the collector writes it, never a settings save.
--
-- lado_self_incidents are the self-watch project's incidents, one per
-- fingerprint. count is every occurrence, cycle_count those since the cycle
-- started (a filed or linked incident whose issue closed starts a new one).
-- samples_json, sessions_json and tasks_json are capped lists the store
-- keeps. duplicate_candidates_json are the issue refs the analysis
-- instructions of the current attempt listed. task_id is the task LADO made
-- for the incident's issue and linked_task_id the live task of the issue it
-- repeats; ON DELETE SET NULL lets DeletePendingLadoTask remove a task whose
-- issue was never confirmed. issue_ref is empty while that task waits for
-- its issue. project_id names projects.id without a foreign key, so the
-- incidents stay with the settings row gone.
--
-- Logs themselves are never stored, only evidence lines. The change triggers
-- live in lado_migrate.go, never here.

-- +goose Up
CREATE TABLE lado_self_watch_settings (
    project_id               TEXT PRIMARY KEY CHECK (project_id <> ''),
    enabled                  INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
    sources_json             TEXT NOT NULL DEFAULT '[]'
        CHECK (json_valid(sources_json) AND json_type(sources_json, '$') = 'array'),
    repository               TEXT NOT NULL DEFAULT '',
    error_min_count          INTEGER NOT NULL DEFAULT 3 CHECK (error_min_count BETWEEN 1 AND 1000),
    warn_min_count           INTEGER NOT NULL DEFAULT 20 CHECK (warn_min_count BETWEEN 1 AND 10000),
    daily_issue_cap          INTEGER NOT NULL DEFAULT 3 CHECK (daily_issue_cap BETWEEN 1 AND 20),
    auto_plan                INTEGER NOT NULL DEFAULT 0 CHECK (auto_plan IN (0, 1)),
    auto_plan_daily_cap      INTEGER NOT NULL DEFAULT 2 CHECK (auto_plan_daily_cap BETWEEN 1 AND 20),
    analysis_daily_cap       INTEGER NOT NULL DEFAULT 3 CHECK (analysis_daily_cap BETWEEN 1 AND 20),
    analysis_timeout_minutes INTEGER NOT NULL DEFAULT 30 CHECK (analysis_timeout_minutes BETWEEN 5 AND 120),
    redact_terms_json        TEXT NOT NULL DEFAULT '[]'
        CHECK (json_valid(redact_terms_json) AND json_type(redact_terms_json, '$') = 'array'),
    cursors_json             TEXT NOT NULL DEFAULT '{}'
        CHECK (json_valid(cursors_json) AND json_type(cursors_json, '$') = 'object'),
    updated_at               TIMESTAMP NOT NULL
);
CREATE UNIQUE INDEX lado_self_watch_settings_one_enabled ON lado_self_watch_settings (enabled) WHERE enabled = 1;

CREATE TABLE lado_self_incidents (
    id                        INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id                TEXT NOT NULL CHECK (project_id <> ''),
    fingerprint               TEXT NOT NULL CHECK (fingerprint <> ''),
    source                    TEXT NOT NULL
        CHECK (source IN ('daemon_log', 'lado_failure', 'ci_flake', 'worker_report', 'automation')),
    level                     TEXT NOT NULL CHECK (level IN ('error', 'warn')),
    kind                      TEXT NOT NULL DEFAULT '',
    location                  TEXT NOT NULL DEFAULT '',
    samples_json              TEXT NOT NULL DEFAULT '[]'
        CHECK (json_valid(samples_json) AND json_type(samples_json, '$') = 'array'),
    count                     INTEGER NOT NULL DEFAULT 0 CHECK (count >= 0),
    cycle_count               INTEGER NOT NULL DEFAULT 0 CHECK (cycle_count >= 0),
    first_seen_at             TIMESTAMP NOT NULL,
    last_seen_at              TIMESTAMP NOT NULL,
    cycle_started_at          TIMESTAMP NOT NULL,
    sessions_json             TEXT NOT NULL DEFAULT '[]'
        CHECK (json_valid(sessions_json) AND json_type(sessions_json, '$') = 'array'),
    tasks_json                TEXT NOT NULL DEFAULT '[]'
        CHECK (json_valid(tasks_json) AND json_type(tasks_json, '$') = 'array'),
    state                     TEXT NOT NULL DEFAULT 'collecting'
        CHECK (state IN ('collecting', 'queued', 'analyzing', 'analyzed', 'filed', 'linked', 'held')),
    held                      TEXT NOT NULL DEFAULT ''
        CHECK (held IN ('', 'issue_cap', 'analysis_cap', 'create_failed', 'mode_off')),
    held_at                   TIMESTAMP,
    analysis_attempts         INTEGER NOT NULL DEFAULT 0 CHECK (analysis_attempts >= 0),
    analysis_session_id       TEXT NOT NULL DEFAULT '',
    analysis_started_at       TIMESTAMP,
    analysis_finished_at      TIMESTAMP,
    duplicate_candidates_json TEXT NOT NULL DEFAULT '[]'
        CHECK (json_valid(duplicate_candidates_json) AND json_type(duplicate_candidates_json, '$') = 'array'),
    analysis                  TEXT NOT NULL DEFAULT '',
    duplicate_of              TEXT NOT NULL DEFAULT '',
    upstream_candidate        INTEGER NOT NULL DEFAULT 0 CHECK (upstream_candidate IN (0, 1)),
    analysis_failure          TEXT NOT NULL DEFAULT '',
    task_id                   TEXT REFERENCES lado_tasks (id) ON DELETE SET NULL,
    issue_ref                 TEXT NOT NULL DEFAULT '',
    previous_issue_ref        TEXT NOT NULL DEFAULT '',
    linked_task_id            TEXT REFERENCES lado_tasks (id) ON DELETE SET NULL,
    issue_created_at          TIMESTAMP,
    auto_plan_requested_at    TIMESTAMP,
    auto_plan_held            TEXT NOT NULL DEFAULT ''
        CHECK (auto_plan_held IN ('', 'cap', 'min_count', 'off', 'failed')),
    ignored                   INTEGER NOT NULL DEFAULT 0 CHECK (ignored IN (0, 1)),
    ignored_at                TIMESTAMP,
    created_at                TIMESTAMP NOT NULL,
    updated_at                TIMESTAMP NOT NULL,
    UNIQUE (project_id, fingerprint)
);
CREATE INDEX lado_self_incidents_by_state ON lado_self_incidents (project_id, state);
CREATE INDEX lado_self_incidents_by_last_seen ON lado_self_incidents (project_id, last_seen_at);
CREATE INDEX lado_self_incidents_by_task ON lado_self_incidents (task_id);
CREATE INDEX lado_self_incidents_by_linked_task ON lado_self_incidents (linked_task_id);
CREATE INDEX lado_self_incidents_by_issue_created ON lado_self_incidents (project_id, issue_created_at);
CREATE INDEX lado_self_incidents_by_auto_plan ON lado_self_incidents (project_id, auto_plan_requested_at);
CREATE INDEX lado_self_incidents_by_analysis_started ON lado_self_incidents (project_id, analysis_started_at);

-- +goose Down
DROP TABLE lado_self_incidents;
DROP TABLE lado_self_watch_settings;
