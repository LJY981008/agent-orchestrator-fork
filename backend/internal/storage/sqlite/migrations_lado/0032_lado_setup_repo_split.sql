-- LADO fork: project setup items and the repository harness split (issue
-- #119, domain.LadoSetupRepoSplit, docs/LJY-PRD/HARNESS.md section 9.9).
--
-- lado_setup_items.project_id names the project that owns an item, empty
-- for a global item. Only Claude Code settings keys, skills, agents and
-- commands can belong to a project. One live item of an owner holds a tool,
-- kind and name, so a project item and the global item of the same name are
-- live together.
--
-- lado_setup_repo_splits keeps each split of a project's repository harness:
-- the base commit it read, the plan hash its presence proof signed, its
-- cleanup task and the task of its latest revert, and where it stands. A
-- project has at most one split pending_merge or reverting.
-- lado_setup_repo_split_entries keeps what a split moves, by position: the
-- repository path and key, the original hash the cleanup task checks, the
-- stored content's blob, where it goes (a project item, the project's
-- instructions or a project connector) and, once activated, the item or
-- connector it created. Kept entries are not stored; the plan hash covers
-- them. project_id, task_id, revert_task_id and connector_id refer to AO's
-- or LADO's rows without a FOREIGN KEY: the task is created after the split.
-- Change triggers live in lado_migrate.go.

-- +goose Up
ALTER TABLE lado_setup_items ADD COLUMN project_id TEXT NOT NULL DEFAULT ''
    CHECK (project_id = '' OR (tool = 'claude-code' AND kind IN ('setting', 'skill', 'agent', 'command')));
DROP INDEX lado_setup_items_live;
CREATE UNIQUE INDEX lado_setup_items_live ON lado_setup_items (tool, kind, name, project_id)
    WHERE deleted_at IS NULL AND restored_at IS NULL;

CREATE TABLE lado_setup_repo_splits (
    id                  TEXT PRIMARY KEY NOT NULL CHECK (id <> ''),
    project_id          TEXT NOT NULL CHECK (project_id <> ''),
    state               TEXT NOT NULL CHECK (state IN ('pending_merge', 'active', 'reverting', 'reverted', 'abandoned')),
    abandon_reason      TEXT NOT NULL DEFAULT '' CHECK (abandon_reason IN ('', 'task_cancelled', 'task_closed_unmerged', 'task_missing', 'discarded')),
    task_id             TEXT NOT NULL DEFAULT '',
    revert_task_id      TEXT NOT NULL DEFAULT '',
    base_ref            TEXT NOT NULL DEFAULT '',
    base_commit         TEXT NOT NULL CHECK (length(base_commit) IN (40, 64)),
    plan_sha256         TEXT NOT NULL CHECK (length(plan_sha256) = 64),
    proof_nonce         TEXT NOT NULL DEFAULT '',
    os                  TEXT NOT NULL CHECK (os <> ''),
    actor               TEXT NOT NULL CHECK (actor <> ''),
    error               TEXT NOT NULL DEFAULT '',
    created_at          TIMESTAMP NOT NULL,
    activated_at        TIMESTAMP,
    revert_requested_at TIMESTAMP,
    ended_at            TIMESTAMP,
    updated_at          TIMESTAMP NOT NULL,
    CHECK ((state = 'abandoned') = (abandon_reason <> '')),
    CHECK ((state IN ('reverted', 'abandoned')) = (ended_at IS NOT NULL)),
    CHECK ((state IN ('pending_merge', 'abandoned')) = (activated_at IS NULL)),
    CHECK (state <> 'reverting' OR revert_requested_at IS NOT NULL)
);
CREATE UNIQUE INDEX lado_setup_repo_splits_open ON lado_setup_repo_splits (project_id)
    WHERE state IN ('pending_merge', 'reverting');
CREATE INDEX lado_setup_repo_splits_project ON lado_setup_repo_splits (project_id, created_at);

CREATE TABLE lado_setup_repo_split_entries (
    split_id            TEXT NOT NULL REFERENCES lado_setup_repo_splits (id),
    position            INTEGER NOT NULL CHECK (position >= 0),
    target              TEXT NOT NULL CHECK (target IN ('item', 'instructions', 'connector')),
    tool                TEXT NOT NULL CHECK (tool IN ('claude-code', 'codex')),
    kind                TEXT NOT NULL,
    name                TEXT NOT NULL CHECK (name <> ''),
    repo_path           TEXT NOT NULL CHECK (repo_path <> ''),
    repo_key            TEXT NOT NULL DEFAULT '',
    original_sha256     TEXT NOT NULL CHECK (length(original_sha256) = 64),
    content_kind        TEXT NOT NULL CHECK (content_kind IN ('file', 'json', 'tree')),
    content_sha256      TEXT NOT NULL CHECK (length(content_sha256) = 64),
    size_bytes          INTEGER NOT NULL CHECK (size_bytes >= 0),
    executable          INTEGER NOT NULL DEFAULT 0 CHECK (executable IN (0, 1)),
    instruction_target  TEXT NOT NULL DEFAULT '' CHECK (instruction_target IN ('', 'worker', 'orchestrator', 'both')),
    connector_key       TEXT NOT NULL DEFAULT '',
    entry_state         TEXT NOT NULL DEFAULT 'pending' CHECK (entry_state IN ('pending', 'active', 'skipped', 'reverted')),
    skip_reason         TEXT NOT NULL DEFAULT '',
    item_id             TEXT REFERENCES lado_setup_items (id),
    connector_id        TEXT NOT NULL DEFAULT '',
    rules_before_sha256 TEXT NOT NULL DEFAULT '' CHECK (rules_before_sha256 = '' OR length(rules_before_sha256) = 64),
    rules_after_sha256  TEXT NOT NULL DEFAULT '' CHECK (rules_after_sha256 = '' OR length(rules_after_sha256) = 64),
    PRIMARY KEY (split_id, position),
    UNIQUE (split_id, repo_path, repo_key),
    CHECK ((target = 'item' AND tool = 'claude-code' AND kind IN ('setting', 'skill', 'agent', 'command')
            AND instruction_target = '' AND connector_key = '')
        OR (target = 'instructions' AND kind = 'instructions' AND instruction_target <> '' AND connector_key = '')
        OR (target = 'connector' AND kind = 'mcp_server' AND instruction_target = '' AND connector_key <> '')),
    CHECK ((entry_state = 'skipped') = (skip_reason <> '')),
    CHECK (entry_state <> 'skipped' OR target = 'connector'),
    CHECK (item_id IS NULL OR target = 'item'),
    CHECK (connector_id = '' OR target = 'connector'),
    CHECK ((rules_before_sha256 = '' AND rules_after_sha256 = '') OR target = 'instructions')
);
CREATE INDEX lado_setup_repo_split_entries_item ON lado_setup_repo_split_entries (item_id);

-- +goose Down
-- Project items end first: without project_id they would become global and
-- reach every project. Instruction blocks and connectors live outside this
-- database and stay.
UPDATE lado_setup_items SET deleted_at = CURRENT_TIMESTAMP
WHERE project_id <> '' AND deleted_at IS NULL AND restored_at IS NULL;
DROP TABLE lado_setup_repo_split_entries;
DROP TABLE lado_setup_repo_splits;
DROP INDEX lado_setup_items_live;
ALTER TABLE lado_setup_items DROP COLUMN project_id;
CREATE UNIQUE INDEX lado_setup_items_live ON lado_setup_items (tool, kind, name)
    WHERE deleted_at IS NULL AND restored_at IS NULL;
