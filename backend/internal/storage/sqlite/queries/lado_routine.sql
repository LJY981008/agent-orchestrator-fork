-- LADO fork: routine commands of LADO execution workers (issue #196,
-- migrations_lado/0041).

-- name: GetLadoRoutineSettings :one
SELECT * FROM lado_routine_settings WHERE project_id = ?;

-- name: UpsertLadoRoutineSettings :exec
INSERT INTO lado_routine_settings (project_id, disabled, extra_commands_json, updated_at)
VALUES (sqlc.arg(project_id), sqlc.arg(disabled), sqlc.arg(extra_commands_json), sqlc.arg(updated_at))
ON CONFLICT (project_id) DO UPDATE SET
    disabled = excluded.disabled,
    extra_commands_json = excluded.extra_commands_json,
    updated_at = excluded.updated_at;

-- name: InsertLadoAutoApproval :one
INSERT INTO lado_auto_approvals (project_id, session_id, harness, category, command, cwd, created_at)
VALUES (
    sqlc.arg(project_id), sqlc.arg(session_id), sqlc.arg(harness), sqlc.arg(category),
    sqlc.arg(command), sqlc.arg(cwd), sqlc.arg(created_at)
)
RETURNING id;

-- name: ListLadoAutoApprovalsByProject :many
SELECT * FROM lado_auto_approvals
WHERE project_id = sqlc.arg(project_id)
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(row_limit);

-- name: ListLadoAutoApprovalsBySession :many
SELECT * FROM lado_auto_approvals
WHERE session_id = sqlc.arg(session_id) AND project_id = sqlc.arg(project_id)
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(row_limit);

-- name: PruneLadoAutoApprovals :execrows
DELETE FROM lado_auto_approvals WHERE created_at < sqlc.arg(before);
