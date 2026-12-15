-- LADO fork: rule change proposals (issue #125, HAR-006,
-- domain.LadoRuleProposal).
--
-- lado_rule_proposal_settings holds the daemon-wide settings as JSON on one
-- row; no row means the defaults, which are off. lado_rule_proposals keeps
-- every proposal: a pending or rejected one holds its (project, key), so a
-- rejected rule is not proposed again and a run cannot add the same key twice.
-- A retire proposal is global and has an empty project. lado_rule_proposal_runs
-- keeps each run, with the hash of the signals it judged.
-- lado_rule_proposal_hits keeps when signals about a user rule were last seen,
-- and goes with the rule. No change trigger: the app reads these on demand.

-- +goose Up
CREATE TABLE lado_rule_proposal_settings (
    id            INTEGER PRIMARY KEY CHECK (id = 1),
    settings_json TEXT NOT NULL CHECK (json_valid(settings_json)),
    updated_at    TIMESTAMP NOT NULL
);

CREATE TABLE lado_rule_proposals (
    id              TEXT PRIMARY KEY NOT NULL CHECK (id <> ''),
    project_id      TEXT NOT NULL DEFAULT '',
    kind            TEXT NOT NULL CHECK (kind IN ('add', 'retire')),
    state           TEXT NOT NULL CHECK (state IN ('pending', 'approved', 'rejected', 'stale')),
    proposal_key    TEXT NOT NULL CHECK (proposal_key <> ''),
    scope           TEXT NOT NULL CHECK (scope IN ('project', 'global')),
    scope_id        TEXT NOT NULL DEFAULT '',
    name            TEXT NOT NULL CHECK (name <> ''),
    category        TEXT NOT NULL DEFAULT '',
    instruction     TEXT NOT NULL DEFAULT '',
    enforcement     TEXT NOT NULL DEFAULT 'prompt' CHECK (enforcement = 'prompt'),
    target_rule_id  TEXT NOT NULL DEFAULT '',
    target_version  INTEGER NOT NULL DEFAULT 0 CHECK (target_version >= 0),
    evidence_json   TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(evidence_json)),
    critiques_json  TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(critiques_json)),
    related_json    TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(related_json)),
    run_id          TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMP NOT NULL,
    decided_at      TIMESTAMP,
    decided_actor   TEXT NOT NULL DEFAULT '',
    decision_reason TEXT NOT NULL DEFAULT '',
    rule_id         TEXT NOT NULL DEFAULT '',
    CHECK ((state = 'pending') = (decided_at IS NULL)),
    CHECK ((scope = 'global') = (scope_id = '')),
    CHECK (kind = 'retire' OR project_id <> ''),
    CHECK (kind = 'add' OR (target_rule_id <> '' AND target_version > 0))
);
CREATE UNIQUE INDEX lado_rule_proposals_open_key
    ON lado_rule_proposals (project_id, proposal_key)
    WHERE state IN ('pending', 'rejected');
CREATE INDEX lado_rule_proposals_by_project ON lado_rule_proposals (project_id, created_at);
CREATE INDEX lado_rule_proposals_by_state ON lado_rule_proposals (state, created_at);

CREATE TABLE lado_rule_proposal_runs (
    id             TEXT PRIMARY KEY NOT NULL CHECK (id <> ''),
    project_id     TEXT NOT NULL CHECK (project_id <> ''),
    run_trigger    TEXT NOT NULL CHECK (run_trigger IN ('schedule', 'manual')),
    state          TEXT NOT NULL CHECK (state IN ('running', 'done', 'nothing_to_do', 'failed')),
    reason         TEXT NOT NULL DEFAULT '',
    calls          INTEGER NOT NULL DEFAULT 0 CHECK (calls >= 0),
    signals        INTEGER NOT NULL DEFAULT 0 CHECK (signals >= 0),
    signals_sha256 TEXT NOT NULL DEFAULT '' CHECK (signals_sha256 = '' OR length(signals_sha256) = 64),
    prs            INTEGER NOT NULL DEFAULT 0 CHECK (prs >= 0),
    candidates     INTEGER NOT NULL DEFAULT 0 CHECK (candidates >= 0),
    proposed       INTEGER NOT NULL DEFAULT 0 CHECK (proposed >= 0),
    refuted_json   TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(refuted_json)),
    error          TEXT NOT NULL DEFAULT '',
    started_at     TIMESTAMP NOT NULL,
    finished_at    TIMESTAMP,
    CHECK ((state = 'running') = (finished_at IS NULL))
);
CREATE INDEX lado_rule_proposal_runs_by_project ON lado_rule_proposal_runs (project_id, started_at);
CREATE INDEX lado_rule_proposal_runs_by_start ON lado_rule_proposal_runs (started_at);

CREATE TABLE lado_rule_proposal_hits (
    rule_id     TEXT PRIMARY KEY NOT NULL REFERENCES lado_rules (id) ON DELETE CASCADE,
    last_hit_at TIMESTAMP NOT NULL,
    hit_count   INTEGER NOT NULL DEFAULT 1 CHECK (hit_count >= 1)
);

-- +goose Down
DROP TABLE lado_rule_proposal_hits;
DROP INDEX lado_rule_proposal_runs_by_start;
DROP INDEX lado_rule_proposal_runs_by_project;
DROP TABLE lado_rule_proposal_runs;
DROP INDEX lado_rule_proposals_by_state;
DROP INDEX lado_rule_proposals_by_project;
DROP INDEX lado_rule_proposals_open_key;
DROP TABLE lado_rule_proposals;
DROP TABLE lado_rule_proposal_settings;
