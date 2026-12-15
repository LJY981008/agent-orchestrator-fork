-- name: InsertLadoApprovalBundle :exec
INSERT INTO lado_approval_bundles (id, project_id, orchestrator_session_id, note, after_task_ids, state, created_at)
VALUES (?, ?, ?, ?, ?, 'proposed', ?);

-- name: InsertLadoApprovalBundleItem :exec
INSERT INTO lado_approval_bundle_items (bundle_id, position, task_id, revision_id, revision_sha256, stage)
VALUES (?, ?, ?, ?, ?, ?);

-- name: GetLadoApprovalBundle :one
SELECT id, project_id, orchestrator_session_id, note, after_task_ids, state, superseded_by,
    created_at, decided_at, proof_nonce
FROM lado_approval_bundles
WHERE id = ?;

-- name: ListLadoApprovalBundleItems :many
SELECT bundle_id, position, task_id, revision_id, revision_sha256, stage, approval_id
FROM lado_approval_bundle_items
WHERE bundle_id = ?
ORDER BY position;

-- name: ListOpenLadoApprovalBundleIDsBySession :many
SELECT id
FROM lado_approval_bundles
WHERE orchestrator_session_id = ? AND state = 'proposed'
ORDER BY created_at, id;

-- name: ListLadoApprovalBundlesBySession :many
SELECT id, project_id, orchestrator_session_id, note, after_task_ids, state, superseded_by,
    created_at, decided_at, proof_nonce
FROM lado_approval_bundles
WHERE orchestrator_session_id = sqlc.arg(session_id)
  AND (state = 'proposed' OR (state IN ('approved', 'dismissed') AND decided_at >= sqlc.arg(decided_since)))
ORDER BY created_at DESC, id DESC;

-- name: SupersedeLadoApprovalBundle :execrows
UPDATE lado_approval_bundles
SET state = 'superseded', superseded_by = ?, decided_at = ?
WHERE id = ? AND state = 'proposed';

-- name: CountLadoApprovalBundlesSupersededBy :one
SELECT COUNT(*) AS superseded
FROM lado_approval_bundles
WHERE superseded_by = ?;

-- name: DismissLadoApprovalBundle :execrows
UPDATE lado_approval_bundles
SET state = 'dismissed', decided_at = ?
WHERE id = ? AND state = 'proposed';

-- name: ApproveLadoApprovalBundleRow :execrows
UPDATE lado_approval_bundles
SET state = 'approved', decided_at = ?, proof_nonce = ?
WHERE id = ? AND state = 'proposed';

-- name: SetLadoApprovalBundleItemApproval :execrows
UPDATE lado_approval_bundle_items
SET approval_id = ?
WHERE bundle_id = ? AND position = ?;

-- name: InsertLadoPlanApprovalWait :exec
INSERT INTO lado_plan_approval_waits (approval_id, wait_task_id, position)
VALUES (?, ?, ?);

-- name: ListLadoPlanApprovalWaits :many
SELECT wait_task_id
FROM lado_plan_approval_waits
WHERE approval_id = ?
ORDER BY position;

-- name: ListLadoValidApprovalWaits :many
SELECT w.wait_task_id
FROM lado_plan_approval_waits w
JOIN lado_plan_approvals a ON a.id = w.approval_id
JOIN lado_plan_revisions r ON r.id = a.revision_id AND r.task_id = a.task_id AND r.sha256 = a.sha256
WHERE a.id = (
        SELECT la.id
        FROM lado_plan_approvals la
        WHERE la.task_id = sqlc.arg(task_id)
        ORDER BY la.approved_at DESC, la.id DESC
        LIMIT 1)
  AND r.number = (
        SELECT MAX(lr.number)
        FROM lado_plan_revisions lr
        WHERE lr.task_id = sqlc.arg(task_id))
ORDER BY w.position;
