-- LADO fork: part reviews and the boundary review (issue #106,
-- domain.LadoPartReview, docs/LJY-PRD/TDD.md section 5.4).
--
-- lado_stage_agents takes the two new stages part_review and
-- boundary_review beside the six of 0034. SQLite cannot change a CHECK
-- constraint, so the table is built again with the same columns, in the same
-- order, and the same rows, as 0029 did for lado_execution_reviews. It has no index but its primary
-- key, no trigger and no table that refers to it.
--
-- lado_part_reviews keeps one row per reviewer attempt of one round of one
-- part of a parts run: the round and attempt are unique per part. A starting
-- row names the client request id of its spawn (spawn_request) until it
-- expires (spawn_expires_at); the worker gate reads it by that id, which the
-- partial unique index serves. ranges_json holds the ranges the reviewer
-- reads, one per repository. part_session_id and reviewer_session_id name AO
-- sessions without a FOREIGN KEY, as lado_task_parts.session_id does.
-- part_done_at is when the part reported done, started_at when the reviewer
-- started, submitted_at when the verdict came in, fix_requested_at when the
-- findings went to the part worker. The table has no change trigger.
--
-- lado_execution_reviews takes verdict_seen_at: when LADO first read the
-- verdict of an AO review round.

-- +goose Up
CREATE TABLE lado_stage_agents_new (
    project_id TEXT NOT NULL,
    stage      TEXT NOT NULL CHECK (stage IN ('plan', 'critic', 'execution', 'part_review', 'integration', 'boundary_review', 'resolve', 'completion')),
    harness    TEXT NOT NULL CHECK (harness <> ''),
    model      TEXT NOT NULL CHECK (model <> ''),
    effort     TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMP NOT NULL,
    PRIMARY KEY (project_id, stage)
);
INSERT INTO lado_stage_agents_new (project_id, stage, harness, model, effort, updated_at)
SELECT project_id, stage, harness, model, effort, updated_at FROM lado_stage_agents;
DROP TABLE lado_stage_agents;
ALTER TABLE lado_stage_agents_new RENAME TO lado_stage_agents;

CREATE TABLE lado_part_reviews (
    id                  TEXT PRIMARY KEY NOT NULL CHECK (id <> ''),
    queue_entry_id      TEXT NOT NULL,
    task_id             TEXT NOT NULL REFERENCES lado_tasks (id),
    part_id             TEXT NOT NULL CHECK (part_id <> ''),
    round               INTEGER NOT NULL CHECK (round >= 1),
    attempt             INTEGER NOT NULL CHECK (attempt >= 1),
    state               TEXT NOT NULL CHECK (state IN ('starting', 'running', 'approved', 'changes_requested', 'handed_off', 'failed', 'cancelled')),
    part_session_id     TEXT NOT NULL DEFAULT '',
    ranges_json         TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(ranges_json)),
    reviewer_session_id TEXT NOT NULL DEFAULT '',
    spawn_request       TEXT NOT NULL DEFAULT '',
    spawn_expires_at    TIMESTAMP,
    harness             TEXT NOT NULL DEFAULT '',
    model               TEXT NOT NULL DEFAULT '',
    effort              TEXT NOT NULL DEFAULT '',
    findings            TEXT NOT NULL DEFAULT '',
    error_message       TEXT NOT NULL DEFAULT '',
    part_done_at        TIMESTAMP NOT NULL,
    started_at          TIMESTAMP,
    submitted_at        TIMESTAMP,
    fix_requested_at    TIMESTAMP,
    updated_at          TIMESTAMP NOT NULL,
    UNIQUE (queue_entry_id, part_id, round, attempt),
    FOREIGN KEY (queue_entry_id, part_id) REFERENCES lado_task_parts (queue_entry_id, part_id),
    -- Only a starting row asks for a spawn; a running row has its reviewer.
    CHECK (state = 'starting' OR spawn_request = ''),
    CHECK (state <> 'running' OR reviewer_session_id <> '')
);
CREATE UNIQUE INDEX lado_part_reviews_by_spawn_request
    ON lado_part_reviews (spawn_request)
    WHERE spawn_request <> '';

ALTER TABLE lado_execution_reviews ADD COLUMN verdict_seen_at TIMESTAMP;

-- +goose Down
ALTER TABLE lado_execution_reviews DROP COLUMN verdict_seen_at;
DROP INDEX lado_part_reviews_by_spawn_request;
DROP TABLE lado_part_reviews;

-- The old table knows the six stages of 0034: the rows of the two new ones
-- go first.
DELETE FROM lado_stage_agents WHERE stage IN ('part_review', 'boundary_review');
CREATE TABLE lado_stage_agents_old (
    project_id TEXT NOT NULL,
    stage      TEXT NOT NULL CHECK (stage IN ('plan', 'critic', 'execution', 'integration', 'resolve', 'completion')),
    harness    TEXT NOT NULL CHECK (harness <> ''),
    model      TEXT NOT NULL CHECK (model <> ''),
    effort     TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMP NOT NULL,
    PRIMARY KEY (project_id, stage)
);
INSERT INTO lado_stage_agents_old (project_id, stage, harness, model, effort, updated_at)
SELECT project_id, stage, harness, model, effort, updated_at FROM lado_stage_agents;
DROP TABLE lado_stage_agents;
ALTER TABLE lado_stage_agents_old RENAME TO lado_stage_agents;
