-- LADO fork: the knowledge gardener stage (issue #188,
-- domain.LadoStageGarden, docs/LJY-PRD/TDD.md section 5.9).
--
-- lado_stage_agents takes the stage garden beside the eight of 0035.
-- SQLite cannot change a CHECK constraint, so the table is built again with
-- the same columns, in the same order, and the same rows, as 0035 did. It
-- has no index but its primary key, no trigger and no table that refers to
-- it.

-- +goose Up
CREATE TABLE lado_stage_agents_new (
    project_id TEXT NOT NULL,
    stage      TEXT NOT NULL CHECK (stage IN ('plan', 'critic', 'execution', 'part_review', 'integration', 'boundary_review', 'resolve', 'completion', 'garden')),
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

-- +goose Down
-- The old table knows the eight stages of 0035: the rows of garden go
-- first.
CREATE TABLE lado_stage_agents_old (
    project_id TEXT NOT NULL,
    stage      TEXT NOT NULL CHECK (stage IN ('plan', 'critic', 'execution', 'part_review', 'integration', 'boundary_review', 'resolve', 'completion')),
    harness    TEXT NOT NULL CHECK (harness <> ''),
    model      TEXT NOT NULL CHECK (model <> ''),
    effort     TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMP NOT NULL,
    PRIMARY KEY (project_id, stage)
);
INSERT INTO lado_stage_agents_old (project_id, stage, harness, model, effort, updated_at)
SELECT project_id, stage, harness, model, effort, updated_at FROM lado_stage_agents WHERE stage <> 'garden';
DROP TABLE lado_stage_agents;
ALTER TABLE lado_stage_agents_old RENAME TO lado_stage_agents;
