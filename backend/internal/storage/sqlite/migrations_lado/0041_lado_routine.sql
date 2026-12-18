-- LADO fork: routine commands of LADO execution workers (issue #196,
-- domain.LadoRoutineSettings, domain.LadoAutoApproval).
--
-- lado_routine_settings holds a project's routine list settings. A project
-- without a row has the default: the list on, no extra commands.
-- extra_commands_json is the developer's command prefixes, in order.
--
-- lado_auto_approvals records each request LADO allowed without asking the
-- developer. session_id names sessions.id without a foreign key and
-- project_id names projects.id without one, so a record stays when its
-- session or project is deleted; the daemon deletes records older than
-- domain.LadoAutoApprovalRetentionDays once a day. command is cut to
-- domain.LadoAutoApprovalCommandMaxLen bytes before it is stored.

-- +goose Up
CREATE TABLE lado_routine_settings (
    project_id          TEXT PRIMARY KEY CHECK (project_id <> ''),
    disabled            INTEGER NOT NULL DEFAULT 0 CHECK (disabled IN (0, 1)),
    extra_commands_json TEXT NOT NULL DEFAULT '[]'
        CHECK (json_valid(extra_commands_json) AND json_type(extra_commands_json, '$') = 'array'),
    updated_at          TIMESTAMP NOT NULL
);

CREATE TABLE lado_auto_approvals (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id TEXT NOT NULL CHECK (project_id <> ''),
    session_id TEXT NOT NULL CHECK (session_id <> ''),
    harness    TEXT NOT NULL DEFAULT '',
    category   TEXT NOT NULL
        CHECK (category IN ('ao_self', 'read', 'build_test', 'artifact_write', 'extra')),
    command    TEXT NOT NULL CHECK (length(CAST(command AS BLOB)) <= 2048),
    cwd        TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL
);
CREATE INDEX lado_auto_approvals_by_project ON lado_auto_approvals (project_id, created_at);
CREATE INDEX lado_auto_approvals_by_session ON lado_auto_approvals (session_id, created_at);
CREATE INDEX lado_auto_approvals_by_created ON lado_auto_approvals (created_at);

-- +goose Down
DROP TABLE lado_auto_approvals;
DROP TABLE lado_routine_settings;
