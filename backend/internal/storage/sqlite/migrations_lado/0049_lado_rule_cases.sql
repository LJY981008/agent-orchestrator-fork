-- LADO fork: a rule proposal is a failure case and a means to stop it
-- (issue #278, domain.LadoRuleFailureCase, domain.LadoRuleMeans).
--
-- lado_rule_proposals is made again (SQLite cannot change a CHECK) as in
-- 0039. Nothing refers to it, so the DROP touches no other table. Its new
-- kind 'issue' files an issue to build the means, with the filing columns of
-- 0044; an approved issue proposal holds its key until closed_at, when its
-- task ended. Its new state 'superseded' is a proposal a run judged again.
-- Every row and the other two indexes stay as they were; task_id is NULL on
-- the old rows. lado_rule_proposal_runs takes the counts of a run's skipped
-- signals, corrections read (NULL: no chat was read) and rejudged proposals.

-- +goose Up
CREATE TABLE lado_rule_proposals_new (
    id                TEXT PRIMARY KEY NOT NULL CHECK (id <> ''),
    project_id        TEXT NOT NULL DEFAULT '',
    kind              TEXT NOT NULL CHECK (kind IN ('add', 'retire', 'issue')),
    state             TEXT NOT NULL CHECK (state IN ('pending', 'approved', 'rejected', 'stale', 'superseded')),
    proposal_key      TEXT NOT NULL CHECK (proposal_key <> ''),
    scope             TEXT NOT NULL CHECK (scope IN ('project', 'global')),
    scope_id          TEXT NOT NULL DEFAULT '',
    name              TEXT NOT NULL CHECK (name <> ''),
    category          TEXT NOT NULL DEFAULT '',
    instruction       TEXT NOT NULL DEFAULT '',
    enforcement       TEXT NOT NULL DEFAULT 'prompt',
    target_rule_id    TEXT NOT NULL DEFAULT '',
    target_version    INTEGER NOT NULL DEFAULT 0 CHECK (target_version >= 0),
    evidence_json     TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(evidence_json)),
    critiques_json    TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(critiques_json)),
    related_json      TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(related_json)),
    run_id            TEXT NOT NULL DEFAULT '',
    created_at        TIMESTAMP NOT NULL,
    decided_at        TIMESTAMP,
    decided_actor     TEXT NOT NULL DEFAULT '',
    decision_reason   TEXT NOT NULL DEFAULT '',
    rule_id           TEXT NOT NULL DEFAULT '',
    role              TEXT NOT NULL DEFAULT '',
    case_json         TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(case_json)),
    means             TEXT NOT NULL DEFAULT '',
    change_text       TEXT NOT NULL DEFAULT '',
    check_json        TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(check_json)),
    ruled_out_json    TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(ruled_out_json)),
    filing_state      TEXT NOT NULL DEFAULT ''
        CHECK (filing_state IN ('', 'filing', 'filed', 'unconfirmed', 'interrupted')),
    task_id           TEXT REFERENCES lado_tasks (id) ON DELETE SET NULL,
    issue_ref         TEXT NOT NULL DEFAULT '',
    plan_requested_at TIMESTAMP,
    plan_attempts     INTEGER NOT NULL DEFAULT 0 CHECK (plan_attempts >= 0),
    plan_error        TEXT NOT NULL DEFAULT '',
    closed_at         TIMESTAMP,
    rejudge_attempts  INTEGER NOT NULL DEFAULT 0 CHECK (rejudge_attempts >= 0),
    CHECK ((state = 'pending') = (decided_at IS NULL)),
    CHECK ((scope = 'global') = (scope_id = '')),
    CHECK (kind = 'retire' OR project_id <> ''),
    CHECK (enforcement = CASE WHEN kind = 'issue' THEN '' ELSE 'prompt' END),
    CHECK (kind <> 'retire' OR (target_rule_id <> '' AND target_version > 0)),
    CHECK (kind <> 'issue' OR means <> ''),
    CHECK (kind = 'issue' OR (filing_state = '' AND closed_at IS NULL)),
    CHECK (closed_at IS NULL OR state = 'approved')
);
INSERT INTO lado_rule_proposals_new (id, project_id, kind, state, proposal_key, scope, scope_id, name, category,
    instruction, enforcement, target_rule_id, target_version, evidence_json, critiques_json, related_json, run_id,
    created_at, decided_at, decided_actor, decision_reason, rule_id)
SELECT id, project_id, kind, state, proposal_key, scope, scope_id, name, category,
    instruction, enforcement, target_rule_id, target_version, evidence_json, critiques_json, related_json, run_id,
    created_at, decided_at, decided_actor, decision_reason, rule_id
FROM lado_rule_proposals;
DROP TABLE lado_rule_proposals;
ALTER TABLE lado_rule_proposals_new RENAME TO lado_rule_proposals;
CREATE UNIQUE INDEX lado_rule_proposals_open_key
    ON lado_rule_proposals (project_id, proposal_key)
    WHERE state IN ('pending', 'rejected')
       OR (kind = 'issue' AND state = 'approved' AND closed_at IS NULL);
CREATE INDEX lado_rule_proposals_by_project ON lado_rule_proposals (project_id, created_at);
CREATE INDEX lado_rule_proposals_by_state ON lado_rule_proposals (state, created_at);

ALTER TABLE lado_rule_proposal_runs ADD COLUMN skipped_signals INTEGER NOT NULL DEFAULT 0 CHECK (skipped_signals >= 0);
ALTER TABLE lado_rule_proposal_runs ADD COLUMN corrections INTEGER CHECK (corrections IS NULL OR corrections >= 0);
ALTER TABLE lado_rule_proposal_runs ADD COLUMN rejudged INTEGER NOT NULL DEFAULT 0 CHECK (rejudged >= 0);

-- +goose Down
-- Loses the issue proposals and every case, means and filing value; superseded becomes stale; older rows stay.
ALTER TABLE lado_rule_proposal_runs DROP COLUMN rejudged;
ALTER TABLE lado_rule_proposal_runs DROP COLUMN corrections;
ALTER TABLE lado_rule_proposal_runs DROP COLUMN skipped_signals;

CREATE TABLE lado_rule_proposals_old (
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
INSERT INTO lado_rule_proposals_old (id, project_id, kind, state, proposal_key, scope, scope_id, name, category,
    instruction, enforcement, target_rule_id, target_version, evidence_json, critiques_json, related_json, run_id,
    created_at, decided_at, decided_actor, decision_reason, rule_id)
SELECT id, project_id, kind, CASE WHEN state = 'superseded' THEN 'stale' ELSE state END, proposal_key, scope, scope_id,
    name, category, instruction, enforcement, target_rule_id, target_version, evidence_json, critiques_json,
    related_json, run_id, created_at, decided_at, decided_actor, decision_reason, rule_id
FROM lado_rule_proposals
WHERE kind <> 'issue';
DROP TABLE lado_rule_proposals;
ALTER TABLE lado_rule_proposals_old RENAME TO lado_rule_proposals;
CREATE UNIQUE INDEX lado_rule_proposals_open_key
    ON lado_rule_proposals (project_id, proposal_key)
    WHERE state IN ('pending', 'rejected');
CREATE INDEX lado_rule_proposals_by_project ON lado_rule_proposals (project_id, created_at);
CREATE INDEX lado_rule_proposals_by_state ON lado_rule_proposals (state, created_at);
