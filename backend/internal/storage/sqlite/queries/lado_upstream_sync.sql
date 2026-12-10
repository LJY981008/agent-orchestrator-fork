-- LADO fork: upstream sync settings and checks (issue #136). Keep these
-- comments ASCII: sqlc locates its edits by byte offset.

-- name: GetLadoUpstreamSync :one
SELECT * FROM lado_upstream_sync
WHERE project_id = ?;

-- The settings the periodic check goes through: an upstream set and the
-- check turned on. Whether one is due is decided in Go.
-- name: ListCheckedLadoUpstreamSyncs :many
SELECT * FROM lado_upstream_sync
WHERE remote <> '' AND check_enabled = 1
ORDER BY project_id;

-- Saving the settings leaves the sync task and the last check as they are.
-- name: UpsertLadoUpstreamSync :exec
INSERT INTO lado_upstream_sync (
    project_id, remote, remote_url, branch, check_enabled,
    interval_days, commit_threshold, overlap_threshold, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (project_id) DO UPDATE SET
    remote            = excluded.remote,
    remote_url        = excluded.remote_url,
    branch            = excluded.branch,
    check_enabled     = excluded.check_enabled,
    interval_days     = excluded.interval_days,
    commit_threshold  = excluded.commit_threshold,
    overlap_threshold = excluded.overlap_threshold,
    updated_at        = excluded.updated_at;

-- A check writes only the last_check columns: the sync task stays.
-- name: RecordLadoUpstreamCheck :execrows
UPDATE lado_upstream_sync
SET last_check_at            = sqlc.arg(at),
    last_check_upstream_sha  = sqlc.arg(upstream_sha),
    last_check_base_sha      = sqlc.arg(base_sha),
    last_check_new_commits   = sqlc.arg(new_commits),
    last_check_overlap_files = sqlc.arg(overlap_files),
    last_check_outcome       = sqlc.arg(outcome),
    last_check_error         = sqlc.arg(error)
WHERE project_id = sqlc.arg(project_id);

-- name: SetLadoUpstreamSyncTask :execrows
UPDATE lado_upstream_sync
SET sync_task_id   = sqlc.arg(task_id),
    sync_issue_ref = sqlc.arg(issue_ref)
WHERE project_id = sqlc.arg(project_id);
