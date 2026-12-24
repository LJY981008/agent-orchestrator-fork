-- LADO fork: the repository of a skill note and of a skill proposal, for a
-- workspace project with several repositories (issue #239,
-- domain/lado_skill_use.go, domain/lado_skill_proposal.go).
--
-- lado_skill_notes.repo is the note's repository: '' for a single-repository
-- project and for a workspace note whose repository LADO could not tell, '.'
-- for the workspace's root folder, otherwise the child's folder
-- (workspace_repos.relative_path). A session has one note of a kind,
-- repository, skill and wrong statement, so the same note in two
-- repositories is two notes. SQLite cannot change a UNIQUE constraint, so the
-- table is built again with the same rows, each with repo ''. The id
-- sequence is carried over, so a note id is never given twice: a skill
-- proposal's signals name notes by id.
--
-- lado_skill_proposals.repo is the repository the proposal's issue goes to
-- ('' for a single-repository project) and other_repos the other workspace
-- children the feature spans, as a JSON array. Proposals made before this
-- migration have '' and '[]'.
--
-- lado_skill_reads does not change: a workspace read keeps the repository in
-- skill_path.
--
-- Down builds lado_skill_notes again without repo. Notes that differ only in
-- their repository would break the old UNIQUE constraint, so it keeps the
-- oldest of them (the lowest id) and drops the others.

-- +goose Up
CREATE TABLE lado_skill_notes_new (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id       TEXT NOT NULL CHECK (project_id <> ''),
    task_id          TEXT NOT NULL CHECK (task_id <> ''),
    session_id       TEXT NOT NULL CHECK (session_id <> ''),
    kind             TEXT NOT NULL CHECK (kind IN ('update', 'candidate', 'extra')),
    repo             TEXT NOT NULL DEFAULT '',
    skill            TEXT NOT NULL CHECK (skill <> ''),
    wrong            TEXT NOT NULL DEFAULT '',
    right_text       TEXT NOT NULL DEFAULT '',
    state            TEXT NOT NULL DEFAULT 'waiting'
        CHECK (state IN ('waiting', 'open', 'assigned', 'done', 'dismissed', 'dropped')),
    assigned_task_id TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMP NOT NULL,
    updated_at       TIMESTAMP NOT NULL,
    UNIQUE (session_id, kind, repo, skill, wrong)
);
INSERT INTO lado_skill_notes_new (
    id, project_id, task_id, session_id, kind, repo, skill, wrong, right_text, state, assigned_task_id, created_at, updated_at
)
SELECT id, project_id, task_id, session_id, kind, '', skill, wrong, right_text, state, assigned_task_id, created_at, updated_at
FROM lado_skill_notes;
DELETE FROM sqlite_sequence WHERE name = 'lado_skill_notes_new';
INSERT INTO sqlite_sequence (name, seq)
SELECT 'lado_skill_notes_new', seq FROM sqlite_sequence WHERE name = 'lado_skill_notes';
DROP TABLE lado_skill_notes;
ALTER TABLE lado_skill_notes_new RENAME TO lado_skill_notes;
CREATE INDEX lado_skill_notes_by_project ON lado_skill_notes (project_id, state, created_at);

ALTER TABLE lado_skill_proposals ADD COLUMN repo TEXT NOT NULL DEFAULT '';
ALTER TABLE lado_skill_proposals ADD COLUMN other_repos TEXT NOT NULL DEFAULT '[]'
    CHECK (json_valid(other_repos) AND json_type(other_repos, '$') = 'array');

-- +goose Down
ALTER TABLE lado_skill_proposals DROP COLUMN other_repos;
ALTER TABLE lado_skill_proposals DROP COLUMN repo;

CREATE TABLE lado_skill_notes_old (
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
INSERT INTO lado_skill_notes_old (
    id, project_id, task_id, session_id, kind, skill, wrong, right_text, state, assigned_task_id, created_at, updated_at
)
SELECT id, project_id, task_id, session_id, kind, skill, wrong, right_text, state, assigned_task_id, created_at, updated_at
FROM lado_skill_notes
WHERE id IN (SELECT MIN(id) FROM lado_skill_notes GROUP BY session_id, kind, skill, wrong);
DELETE FROM sqlite_sequence WHERE name = 'lado_skill_notes_old';
INSERT INTO sqlite_sequence (name, seq)
SELECT 'lado_skill_notes_old', seq FROM sqlite_sequence WHERE name = 'lado_skill_notes';
DROP TABLE lado_skill_notes;
ALTER TABLE lado_skill_notes_old RENAME TO lado_skill_notes;
CREATE INDEX lado_skill_notes_by_project ON lado_skill_notes (project_id, state, created_at);
