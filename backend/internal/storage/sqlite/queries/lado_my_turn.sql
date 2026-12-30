-- name: ListOpenLadoApprovalBundlesByProject :many
SELECT id, project_id, orchestrator_session_id, note, after_task_ids, state, superseded_by,
    created_at, decided_at, proof_nonce
FROM lado_approval_bundles
WHERE project_id = ? AND state = 'proposed'
ORDER BY created_at, id;

-- name: ListLadoVerifiedAtForSessions :many
SELECT session_id, verified_at
FROM lado_execution_timings
WHERE session_id IN (sqlc.slice('session_ids')) AND verified_at IS NOT NULL;

-- name: ListLadoOpenDBChangeRunTimes :many
SELECT execution_session_id, created_at
FROM lado_db_change_runs
WHERE project_id = ? AND state <> 'done' AND execution_session_id <> ''
ORDER BY created_at, id;

-- name: GetLadoMyTurnPlanApproval :one
SELECT a.id
FROM lado_plan_approvals a
JOIN lado_tasks t ON t.id = a.task_id
WHERE a.revision_id = sqlc.arg(revision_id) AND t.project_id = sqlc.arg(project_id)
ORDER BY a.approved_at DESC, a.id DESC
LIMIT 1;

-- name: ListLadoMyTurnBundleApprovals :many
SELECT CAST(i.approval_id AS TEXT) AS approval_id
FROM lado_approval_bundle_items i
JOIN lado_approval_bundles b ON b.id = i.bundle_id
WHERE b.id = sqlc.arg(bundle_id) AND b.project_id = sqlc.arg(project_id) AND i.approval_id IS NOT NULL
ORDER BY i.position;

-- name: GetLadoMyTurnIntegrationApproval :one
SELECT a.id
FROM lado_integration_approvals a
JOIN lado_executions e ON e.session_id = a.execution_session_id
JOIN lado_tasks t ON t.id = e.task_id
WHERE a.execution_session_id = sqlc.arg(session_id) AND t.project_id = sqlc.arg(project_id)
ORDER BY a.approved_at DESC, a.id DESC
LIMIT 1;

-- name: GetLadoMyTurnAskAnswer :one
SELECT id
FROM lado_ask_answers
WHERE project_id = sqlc.arg(project_id) AND session_id = sqlc.arg(session_id) AND ask_key = sqlc.arg(ask_key)
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: GetLadoMyTurnDBChangeRun :one
SELECT id
FROM lado_db_change_runs
WHERE project_id = sqlc.arg(project_id) AND execution_session_id = sqlc.arg(session_id)
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: CountLadoMyTurnHandled :one
SELECT COUNT(*)
FROM lado_audit_events
WHERE subject_kind = sqlc.arg(subject_kind) AND subject_id = sqlc.arg(subject_id) AND action = 'my_turn.handled';
