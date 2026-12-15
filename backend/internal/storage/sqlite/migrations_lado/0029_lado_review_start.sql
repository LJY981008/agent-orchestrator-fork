-- LADO fork: when LADO starts its AO review round on a PR head (issue #107,
-- domain.LadoReviewStart, docs/LJY-PRD/TDD.md section 8.5).
--
-- lado_project_settings.review_start is 'with_checks' (the review runs
-- alongside the required CI checks and the check commands) or 'after_checks'
-- (the review waits until every check passes, as before #107). The column
-- default is 'with_checks', so existing rows and new rows both start the
-- review with the checks.
--
-- lado_execution_timings.review_start is the project's review start when an
-- execution's head first verified, for a plan that requires a review, and ''
-- otherwise. Executions that verified before this migration with a LADO
-- review round verified under the only behaviour there was, 'after_checks'.
--
-- lado_execution_reviews.round was limited to 1..3 (0008). With
-- 'with_checks' only the rounds the review made the head change count toward
-- the cap of three, and LADO starts at most domain.LadoReviewRoundLimit
-- rounds, so the round takes any number from 1 up. SQLite cannot change a
-- CHECK constraint, so the table is built again with the same columns, in the
-- same order, and the same rows. The table has no index, trigger or table
-- that refers to it. The down migration keeps the rebuilt table: going back
-- to 1..3 would have to drop the rounds above 3.

-- +goose Up
ALTER TABLE lado_project_settings
    ADD COLUMN review_start TEXT NOT NULL DEFAULT 'with_checks' CHECK (review_start IN ('with_checks', 'after_checks'));

ALTER TABLE lado_execution_timings
    ADD COLUMN review_start TEXT NOT NULL DEFAULT '' CHECK (review_start IN ('', 'with_checks', 'after_checks'));
UPDATE lado_execution_timings
SET review_start = 'after_checks'
WHERE verified_at IS NOT NULL
  AND EXISTS (
      SELECT 1 FROM lado_execution_reviews r
      WHERE r.execution_session_id = lado_execution_timings.session_id
  );

CREATE TABLE lado_execution_reviews_new (
    review_run_id        TEXT PRIMARY KEY CHECK (review_run_id <> ''),
    execution_session_id TEXT NOT NULL REFERENCES lado_executions (session_id),
    head_sha             TEXT NOT NULL,
    round                INTEGER NOT NULL CHECK (round >= 1),
    created_at           TIMESTAMP NOT NULL,
    cancelled_at         TIMESTAMP,
    pr_url               TEXT NOT NULL DEFAULT ''
);
INSERT INTO lado_execution_reviews_new (review_run_id, execution_session_id, head_sha, round, created_at, cancelled_at, pr_url)
SELECT review_run_id, execution_session_id, head_sha, round, created_at, cancelled_at, pr_url FROM lado_execution_reviews;
DROP TABLE lado_execution_reviews;
ALTER TABLE lado_execution_reviews_new RENAME TO lado_execution_reviews;

-- +goose Down
-- lado_execution_reviews keeps CHECK (round >= 1): see the note above.
ALTER TABLE lado_execution_timings DROP COLUMN review_start;

ALTER TABLE lado_project_settings DROP COLUMN review_start;
