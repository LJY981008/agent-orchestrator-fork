-- LADO fork: the fails of verification items per PR head (issue #126,
-- docs/LJY-PRD/TDD.md section 5.11). Keep this file ASCII: sqlc 1.31 cuts a
-- query after a non-ASCII character.

-- name: OpenLadoVerifyItemFail :execrows
-- Adds an open fail unless the execution, head and kind have one already
-- (the partial unique index lado_verify_item_fails_open); then nothing
-- changes and the open row keeps its first fail time and code.
INSERT INTO lado_verify_item_fails (
    id, execution_session_id, pr_url, head_sha, kind, code, failed_at
) VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING;

-- name: ClearLadoVerifyItemFail :execrows
-- Clears the open fail of the execution, head and kind, if there is one. The
-- rows of other heads and the cleared rows stay as they are.
UPDATE lado_verify_item_fails
SET cleared_at = sqlc.arg(cleared_at),
    cleared_outcome = sqlc.arg(cleared_outcome)
WHERE lado_verify_item_fails.execution_session_id = sqlc.arg(execution_session_id)
  AND lado_verify_item_fails.head_sha = sqlc.arg(head_sha)
  AND lado_verify_item_fails.kind = sqlc.arg(kind)
  AND lado_verify_item_fails.cleared_at IS NULL;

-- name: ListLadoVerifyItemFails :many
-- The fails of the given executions, by execution and in the order they
-- opened.
SELECT id, execution_session_id, pr_url, head_sha, kind, code, failed_at, cleared_at, cleared_outcome
FROM lado_verify_item_fails
WHERE execution_session_id IN (sqlc.slice('session_ids'))
ORDER BY execution_session_id, failed_at, id;

-- name: FirstLadoVerifyItemFailAt :one
-- The first fail time of the executions of the project's tasks. No row means
-- no fail was recorded in the project.
SELECT f.failed_at
FROM lado_verify_item_fails f
JOIN lado_executions e ON e.session_id = f.execution_session_id
JOIN lado_tasks t ON t.id = e.task_id
WHERE t.project_id = sqlc.arg(project_id)
ORDER BY f.failed_at
LIMIT 1;
