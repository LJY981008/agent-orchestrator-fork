-- LADO fork: part reviews (issue #106). Every state change names the states
-- it may leave, so a write from a stale read changes nothing.

-- name: InsertLadoPartReview :exec
INSERT INTO lado_part_reviews (
    id, queue_entry_id, task_id, part_id, round, attempt, state,
    part_session_id, ranges_json, reviewer_session_id, spawn_request, spawn_expires_at,
    harness, model, effort, findings, error_message,
    part_done_at, started_at, submitted_at, fix_requested_at, updated_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?
);

-- name: LinkLadoPartReviewSession :execrows
-- A starting row takes its reviewer session and stops asking for a spawn.
-- The start time the row already has stays.
UPDATE lado_part_reviews
SET state = 'running',
    reviewer_session_id = sqlc.arg(reviewer_session_id),
    spawn_request = '',
    started_at = COALESCE(lado_part_reviews.started_at, sqlc.arg(at)),
    updated_at = sqlc.arg(at)
WHERE lado_part_reviews.id = sqlc.arg(id)
  AND lado_part_reviews.state = 'starting';

-- name: SetLadoPartReviewState :execrows
-- Moves a row from one of the given states. Findings, an error text and a
-- submit time replace the stored ones only when given.
UPDATE lado_part_reviews
SET state = sqlc.arg(to_state),
    spawn_request = '',
    findings = COALESCE(sqlc.narg(findings), lado_part_reviews.findings),
    error_message = COALESCE(sqlc.narg(error_message), lado_part_reviews.error_message),
    submitted_at = COALESCE(sqlc.narg(submitted_at), lado_part_reviews.submitted_at),
    updated_at = sqlc.arg(updated_at)
WHERE lado_part_reviews.id = sqlc.arg(id)
  AND lado_part_reviews.state IN (sqlc.slice('from_states'));

-- name: MarkLadoPartReviewFixRequested :execrows
-- Records once that the findings of a row that asks for changes went to the
-- part worker.
UPDATE lado_part_reviews
SET fix_requested_at = sqlc.arg(at),
    updated_at = sqlc.arg(at)
WHERE lado_part_reviews.id = sqlc.arg(id)
  AND lado_part_reviews.state = 'changes_requested'
  AND lado_part_reviews.fix_requested_at IS NULL;

-- name: GetLadoPartReview :one
SELECT *
FROM lado_part_reviews
WHERE id = ?;

-- name: ListLadoPartReviews :many
SELECT *
FROM lado_part_reviews
WHERE queue_entry_id = ?
ORDER BY part_id, round, attempt;

-- name: GetLadoPartReviewSpawnGrant :one
-- The row that asks for the spawn of the client request id, with the
-- project of its task.
SELECT r.state, r.spawn_expires_at, t.project_id
FROM lado_part_reviews r
JOIN lado_tasks t ON t.id = r.task_id
WHERE r.spawn_request = sqlc.arg(spawn_request)
  AND r.id = sqlc.arg(id);
