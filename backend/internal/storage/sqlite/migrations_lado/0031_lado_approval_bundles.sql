-- LADO fork: approval bundles and the waits of approvals (issue #141,
-- domain.LadoApprovalBundle, docs/LJY-PRD/adr/0021-approval-bundles.md).
--
-- lado_approval_bundles keeps each proposal of an orchestrator: its project
-- and session, its note and the tasks outside it that it waits for (a JSON
-- array of task ids), and where it stands. A newer proposal of the same
-- session supersedes the open one and names itself in superseded_by; an
-- approved one keeps the nonce of the presence proof that approved it.
-- lado_approval_bundle_items keeps the revisions it pins, by position, with
-- their stage and, once approved, the approval each became.
-- lado_plan_approval_waits keeps the tasks an approval waits for: the
-- dispatcher starts its entry only once each of them merged, and position
-- keeps the order the bundle gave them (after first, then by stage). A wait
-- belongs to its approval, so a newer approval of the task has none unless it
-- was given its own. project_id and orchestrator_session_id refer to AO's
-- tables without a FOREIGN KEY or change trigger: the card polls.

-- +goose Up
CREATE TABLE lado_approval_bundles (
    id                      TEXT PRIMARY KEY NOT NULL CHECK (id <> ''),
    project_id              TEXT NOT NULL CHECK (project_id <> ''),
    orchestrator_session_id TEXT NOT NULL CHECK (orchestrator_session_id <> ''),
    note                    TEXT NOT NULL DEFAULT '',
    after_task_ids          TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(after_task_ids) AND json_type(after_task_ids) = 'array'),
    state                   TEXT NOT NULL CHECK (state IN ('proposed', 'approved', 'dismissed', 'superseded')),
    superseded_by           TEXT NOT NULL DEFAULT '',
    created_at              TIMESTAMP NOT NULL,
    decided_at              TIMESTAMP,
    proof_nonce             TEXT NOT NULL DEFAULT '',
    CHECK ((state = 'proposed') = (decided_at IS NULL)),
    CHECK ((state = 'superseded') = (superseded_by <> '')),
    CHECK ((state = 'approved') = (proof_nonce <> ''))
);
CREATE INDEX lado_approval_bundles_session ON lado_approval_bundles (orchestrator_session_id, state, created_at);
CREATE INDEX lado_approval_bundles_superseded_by ON lado_approval_bundles (superseded_by);

CREATE TABLE lado_approval_bundle_items (
    bundle_id       TEXT NOT NULL REFERENCES lado_approval_bundles (id),
    position        INTEGER NOT NULL CHECK (position >= 0),
    task_id         TEXT NOT NULL REFERENCES lado_tasks (id),
    revision_id     TEXT NOT NULL REFERENCES lado_plan_revisions (id),
    revision_sha256 TEXT NOT NULL CHECK (length(revision_sha256) = 64),
    stage           INTEGER NOT NULL CHECK (stage >= 1),
    approval_id     TEXT REFERENCES lado_plan_approvals (id),
    PRIMARY KEY (bundle_id, position),
    UNIQUE (bundle_id, task_id)
);

CREATE TABLE lado_plan_approval_waits (
    approval_id  TEXT NOT NULL REFERENCES lado_plan_approvals (id),
    wait_task_id TEXT NOT NULL REFERENCES lado_tasks (id),
    position     INTEGER NOT NULL CHECK (position >= 0),
    PRIMARY KEY (approval_id, wait_task_id),
    UNIQUE (approval_id, position)
);
CREATE INDEX lado_plan_approval_waits_task ON lado_plan_approval_waits (wait_task_id);

-- +goose Down
DROP TABLE lado_plan_approval_waits;
DROP TABLE lado_approval_bundle_items;
DROP TABLE lado_approval_bundles;
