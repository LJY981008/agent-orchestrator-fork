-- LADO fork: the fails of verification items per PR head (issue #126,
-- domain.LadoVerifyItemFail, docs/LJY-PRD/TDD.md section 5.11).
--
-- lado_verifications keeps one record per execution and head and rewrites it
-- at every computation, so a fail that a later wait or pass replaced on the
-- same head leaves no trace there. lado_verify_item_fails keeps one row per
-- fail of an item on a head: failed_at is when the verification loop first
-- saw the item fail on the head, cleared_at and cleared_outcome when a later
-- pass, confirm or info on the same head cleared it. An execution, head and
-- kind have at most one open row (the partial unique index); a fail after
-- the clearing opens a new row. The table has no change trigger: nothing
-- watches it live, the review metrics read it on request.
--
-- lado_audit_events_by_subject lets the review metrics read the integration
-- approvals and revocations of executions, and the part events of queue
-- entries, without scanning the whole audit log. The append-only triggers
-- of lado_audit_events refuse updates and deletes, not a new index.

-- +goose Up
CREATE TABLE lado_verify_item_fails (
    id                   TEXT PRIMARY KEY NOT NULL CHECK (id <> ''),
    execution_session_id TEXT NOT NULL REFERENCES lado_executions (session_id),
    pr_url               TEXT NOT NULL DEFAULT '',
    head_sha             TEXT NOT NULL CHECK (head_sha <> ''),
    kind                 TEXT NOT NULL CHECK (kind <> ''),
    code                 TEXT NOT NULL DEFAULT '',
    failed_at            TIMESTAMP NOT NULL,
    cleared_at           TIMESTAMP,
    cleared_outcome      TEXT NOT NULL DEFAULT '' CHECK (cleared_outcome IN ('', 'pass', 'confirm', 'info')),
    CHECK ((cleared_at IS NULL) = (cleared_outcome = ''))
);
CREATE UNIQUE INDEX lado_verify_item_fails_open
    ON lado_verify_item_fails (execution_session_id, head_sha, kind)
    WHERE cleared_at IS NULL;
CREATE INDEX lado_verify_item_fails_by_execution
    ON lado_verify_item_fails (execution_session_id, failed_at);

CREATE INDEX lado_audit_events_by_subject ON lado_audit_events (subject_kind, subject_id, action);

-- +goose Down
DROP INDEX lado_audit_events_by_subject;
DROP TABLE lado_verify_item_fails;
