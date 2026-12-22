-- LADO fork: whether LADO workers read the skills their plan named, and the
-- skill notes they report (issue #236, domain/lado_skill_use.go).
--
-- lado_skill_scans keeps how far LADO read each transcript file of a worker
-- session: state_json is the scanner's resume state (offset and the calls
-- still waiting for their result), problem why the transcript could not be
-- judged ('' when it could).
--
-- lado_skill_reads keeps one row per skill a session was to read, or reported
-- reading beyond its plan, written before the skill is read: skill is the
-- name the plan or the report wrote, listed whether it was on the project's
-- skill list, skill_path and how the read that was seen ('' before one),
-- ambiguous whether a command named its path without LADO telling it read
-- it, read_at the first read (NULL before one; never cleared).
--
-- lado_skill_notes keeps the skill notes workers report: an update of a
-- wrong skill, a candidate skill, or a skill read beyond the plan (extra).
-- right_text is what is true now, for an update. A session has one note of a
-- kind, skill and wrong statement. assigned_task_id is the upkeep task that
-- took it ('' before).
--
-- No table has a foreign key: the rows name sessions, tasks and projects so
-- that they stay while those change, as the other LADO records do.

-- +goose Up
CREATE TABLE lado_skill_scans (
    session_id  TEXT NOT NULL CHECK (session_id <> ''),
    source_path TEXT NOT NULL CHECK (source_path <> ''),
    state_json  TEXT NOT NULL DEFAULT '{}'
        CHECK (json_valid(state_json) AND json_type(state_json, '$') = 'object'),
    problem     TEXT NOT NULL DEFAULT '',
    scanned_at  TIMESTAMP NOT NULL,
    PRIMARY KEY (session_id, source_path)
);

CREATE TABLE lado_skill_reads (
    session_id TEXT NOT NULL CHECK (session_id <> ''),
    skill      TEXT NOT NULL CHECK (skill <> ''),
    listed     INTEGER NOT NULL DEFAULT 0 CHECK (listed IN (0, 1)),
    skill_path TEXT NOT NULL DEFAULT '',
    how        TEXT NOT NULL DEFAULT ''
        CHECK (how IN ('', 'skill_tool', 'file_read', 'shell_read')),
    ambiguous  INTEGER NOT NULL DEFAULT 0 CHECK (ambiguous IN (0, 1)),
    read_at    TIMESTAMP,
    PRIMARY KEY (session_id, skill)
);

CREATE TABLE lado_skill_notes (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id       TEXT NOT NULL CHECK (project_id <> ''),
    task_id          TEXT NOT NULL CHECK (task_id <> ''),
    session_id       TEXT NOT NULL CHECK (session_id <> ''),
    kind             TEXT NOT NULL CHECK (kind IN ('update', 'candidate', 'extra')),
    skill            TEXT NOT NULL CHECK (skill <> ''),
    wrong            TEXT NOT NULL DEFAULT '',
    right_text       TEXT NOT NULL DEFAULT '',
    state            TEXT NOT NULL DEFAULT 'waiting'
        CHECK (state IN ('waiting', 'open', 'assigned', 'done', 'dismissed', 'dropped')),
    assigned_task_id TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMP NOT NULL,
    updated_at       TIMESTAMP NOT NULL,
    UNIQUE (session_id, kind, skill, wrong)
);
CREATE INDEX lado_skill_notes_by_project ON lado_skill_notes (project_id, state, created_at);

-- +goose Down
DROP TABLE lado_skill_notes;
DROP TABLE lado_skill_reads;
DROP TABLE lado_skill_scans;
