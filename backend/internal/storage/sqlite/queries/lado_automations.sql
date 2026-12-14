-- LADO fork: automation access, extra allowances, launches (issue #135) and
-- the reports LADO closed automation runs with (issue #164). ASCII only: sqlc corrupts SQL around non-ASCII text.

-- name: GetLadoAutomationAccess :one
SELECT automation_id, access, allowances, updated_at
FROM lado_automation_access
WHERE automation_id = ?;

-- Changes the access only; a new row gets no allowances.
-- name: UpsertLadoAutomationAccess :exec
INSERT INTO lado_automation_access (automation_id, access, updated_at)
VALUES (sqlc.arg(automation_id), sqlc.arg(access), sqlc.arg(updated_at))
ON CONFLICT (automation_id) DO UPDATE SET
    access = excluded.access,
    updated_at = excluded.updated_at;

-- Changes the allowances only; a new row is read_only.
-- name: UpsertLadoAutomationAllowances :exec
INSERT INTO lado_automation_access (automation_id, allowances, updated_at)
VALUES (sqlc.arg(automation_id), sqlc.arg(allowances), sqlc.arg(updated_at))
ON CONFLICT (automation_id) DO UPDATE SET
    allowances = excluded.allowances,
    updated_at = excluded.updated_at;

-- A session started again keeps one row with its latest launch.
-- name: UpsertLadoAutomationLaunch :exec
INSERT INTO lado_automation_launches (session_id, automation_id, access, allowances_sha256, launched_at)
VALUES (sqlc.arg(session_id), sqlc.arg(automation_id), sqlc.arg(access), sqlc.arg(allowances_sha256), sqlc.arg(launched_at))
ON CONFLICT (session_id) DO UPDATE SET
    automation_id = excluded.automation_id,
    access = excluded.access,
    allowances_sha256 = excluded.allowances_sha256,
    launched_at = excluded.launched_at;

-- name: GetLadoAutomationLaunch :one
SELECT session_id, automation_id, access, allowances_sha256, launched_at
FROM lado_automation_launches
WHERE session_id = ?;

-- The newest report a session made at or after since.
-- name: GetLadoAutomationSessionReport :one
SELECT id, state, note, created_at
FROM reports
WHERE session_id = sqlc.arg(session_id)
  AND created_at >= sqlc.arg(since)
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- The first record of a run wins.
-- name: InsertLadoAutomationRunReport :execrows
INSERT OR IGNORE INTO lado_automation_run_reports
    (run_id, automation_id, session_id, report_id, state, note, reported_at, settled_at)
VALUES (sqlc.arg(run_id), sqlc.arg(automation_id), sqlc.arg(session_id), sqlc.arg(report_id),
    sqlc.arg(state), sqlc.arg(note), sqlc.arg(reported_at), sqlc.arg(settled_at));

-- An automation's run reports, newest first.
-- name: ListLadoAutomationRunReports :many
SELECT run_id, automation_id, session_id, report_id, state, note, reported_at, settled_at
FROM lado_automation_run_reports
WHERE automation_id = sqlc.arg(automation_id)
ORDER BY settled_at DESC, run_id DESC
LIMIT sqlc.arg(row_limit);

-- Failed runs of automations of projects in LADO mode that finished at or
-- after since, oldest first, without the runs a newer occurrence superseded.
-- name: ListLadoAutomationFailureNoticeFacts :many
SELECT r.id, r.automation_id, a.display_name, a.project_id,
    CAST(COALESCE(r.error_message, '') AS TEXT) AS error_message,
    r.finished_at
FROM automation_runs r
JOIN automations a ON a.id = r.automation_id
JOIN lado_project_settings s ON s.project_id = a.project_id AND s.lado_mode = 1
WHERE r.status = 'failed'
  AND r.finished_at IS NOT NULL
  AND r.finished_at >= sqlc.arg(since)
  AND (r.error_message IS NULL OR r.error_message <> sqlc.arg(superseded_message))
ORDER BY r.finished_at, r.id;
