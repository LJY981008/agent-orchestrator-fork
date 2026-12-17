-- LADO fork: self-watch (issue #170, migrations_lado/0036).

-- name: GetLadoSelfWatchSettings :one
SELECT * FROM lado_self_watch_settings WHERE project_id = ?;

-- name: GetEnabledLadoSelfWatchSettings :one
SELECT * FROM lado_self_watch_settings WHERE enabled = 1 ORDER BY project_id LIMIT 1;

-- name: UpsertLadoSelfWatchSettings :exec
-- The cursors are left as stored; a new row starts with none.
INSERT INTO lado_self_watch_settings (
    project_id, enabled, sources_json, repository, error_min_count, warn_min_count,
    daily_issue_cap, auto_plan, auto_plan_daily_cap, analysis_daily_cap,
    analysis_timeout_minutes, redact_terms_json, updated_at
) VALUES (
    sqlc.arg(project_id), sqlc.arg(enabled), sqlc.arg(sources_json), sqlc.arg(repository),
    sqlc.arg(error_min_count), sqlc.arg(warn_min_count), sqlc.arg(daily_issue_cap),
    sqlc.arg(auto_plan), sqlc.arg(auto_plan_daily_cap), sqlc.arg(analysis_daily_cap),
    sqlc.arg(analysis_timeout_minutes), sqlc.arg(redact_terms_json), sqlc.arg(updated_at)
)
ON CONFLICT (project_id) DO UPDATE SET
    enabled = excluded.enabled,
    sources_json = excluded.sources_json,
    repository = excluded.repository,
    error_min_count = excluded.error_min_count,
    warn_min_count = excluded.warn_min_count,
    daily_issue_cap = excluded.daily_issue_cap,
    auto_plan = excluded.auto_plan,
    auto_plan_daily_cap = excluded.auto_plan_daily_cap,
    analysis_daily_cap = excluded.analysis_daily_cap,
    analysis_timeout_minutes = excluded.analysis_timeout_minutes,
    redact_terms_json = excluded.redact_terms_json,
    updated_at = excluded.updated_at;

-- name: SetLadoSelfWatchCursors :execrows
UPDATE lado_self_watch_settings SET cursors_json = sqlc.arg(cursors_json)
WHERE project_id = sqlc.arg(project_id);

-- name: GetLadoSelfIncident :one
SELECT * FROM lado_self_incidents WHERE id = ?;

-- name: GetLadoSelfIncidentByFingerprint :one
SELECT * FROM lado_self_incidents WHERE project_id = ? AND fingerprint = ?;

-- name: InsertLadoSelfIncident :one
INSERT INTO lado_self_incidents (
    project_id, fingerprint, source, level, kind, location, samples_json,
    count, cycle_count, first_seen_at, last_seen_at, cycle_started_at,
    sessions_json, tasks_json, created_at, updated_at
) VALUES (
    sqlc.arg(project_id), sqlc.arg(fingerprint), sqlc.arg(source), sqlc.arg(level),
    sqlc.arg(kind), sqlc.arg(location), sqlc.arg(samples_json), sqlc.arg(count),
    sqlc.arg(cycle_count), sqlc.arg(first_seen_at), sqlc.arg(last_seen_at),
    sqlc.arg(cycle_started_at), sqlc.arg(sessions_json), sqlc.arg(tasks_json),
    sqlc.arg(created_at), sqlc.arg(updated_at)
)
RETURNING id;

-- name: UpdateLadoSelfIncident :execrows
-- Every column but the identity and the creation time; the store reads the
-- row in the same transaction and writes it back changed.
UPDATE lado_self_incidents SET
    kind = sqlc.arg(kind),
    location = sqlc.arg(location),
    samples_json = sqlc.arg(samples_json),
    count = sqlc.arg(count),
    cycle_count = sqlc.arg(cycle_count),
    first_seen_at = sqlc.arg(first_seen_at),
    last_seen_at = sqlc.arg(last_seen_at),
    cycle_started_at = sqlc.arg(cycle_started_at),
    sessions_json = sqlc.arg(sessions_json),
    tasks_json = sqlc.arg(tasks_json),
    state = sqlc.arg(state),
    held = sqlc.arg(held),
    held_at = sqlc.arg(held_at),
    analysis_attempts = sqlc.arg(analysis_attempts),
    analysis_session_id = sqlc.arg(analysis_session_id),
    analysis_started_at = sqlc.arg(analysis_started_at),
    analysis_finished_at = sqlc.arg(analysis_finished_at),
    duplicate_candidates_json = sqlc.arg(duplicate_candidates_json),
    analysis = sqlc.arg(analysis),
    duplicate_of = sqlc.arg(duplicate_of),
    upstream_candidate = sqlc.arg(upstream_candidate),
    analysis_failure = sqlc.arg(analysis_failure),
    task_id = sqlc.arg(task_id),
    issue_ref = sqlc.arg(issue_ref),
    previous_issue_ref = sqlc.arg(previous_issue_ref),
    linked_task_id = sqlc.arg(linked_task_id),
    issue_created_at = sqlc.arg(issue_created_at),
    auto_plan_requested_at = sqlc.arg(auto_plan_requested_at),
    auto_plan_held = sqlc.arg(auto_plan_held),
    ignored = sqlc.arg(ignored),
    ignored_at = sqlc.arg(ignored_at),
    updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id);

-- name: ListLadoSelfActiveIncidents :many
SELECT * FROM lado_self_incidents
WHERE project_id = sqlc.arg(project_id) AND state NOT IN ('filed', 'linked')
ORDER BY last_seen_at DESC, id DESC;

-- name: ListLadoSelfSettledIncidents :many
SELECT * FROM lado_self_incidents
WHERE project_id = sqlc.arg(project_id) AND state IN ('filed', 'linked')
ORDER BY last_seen_at DESC, id DESC
LIMIT sqlc.arg(row_limit);

-- name: ListLadoSelfIncidentsByState :many
SELECT * FROM lado_self_incidents
WHERE project_id = sqlc.arg(project_id) AND state IN (sqlc.slice('states'))
ORDER BY id;

-- name: SetLadoSelfAutoPlan :execrows
UPDATE lado_self_incidents
SET auto_plan_requested_at = sqlc.arg(auto_plan_requested_at),
    auto_plan_held = sqlc.arg(auto_plan_held),
    updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id);

-- name: SetLadoSelfIncidentIgnored :execrows
UPDATE lado_self_incidents
SET ignored = sqlc.arg(ignored), ignored_at = sqlc.arg(ignored_at), updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id) AND project_id = sqlc.arg(project_id);

-- name: CountLadoSelfIssuesSince :one
SELECT COUNT(*) FROM lado_self_incidents
WHERE project_id = sqlc.arg(project_id) AND issue_created_at >= sqlc.arg(since);

-- name: CountLadoSelfAutoPlansSince :one
SELECT COUNT(*) FROM lado_self_incidents
WHERE project_id = sqlc.arg(project_id) AND auto_plan_requested_at >= sqlc.arg(since);

-- name: CountLadoSelfAnalysesSince :one
SELECT COUNT(*) FROM lado_self_incidents
WHERE project_id = sqlc.arg(project_id) AND analysis_started_at >= sqlc.arg(since);

-- The probes. Each reads one table from a time on, the same time included,
-- in time and key order; the store merges them. A replaced plan request is
-- the developer's own doing and is left out.

-- name: ListLadoSelfFailedPlanRequests :many
SELECT r.id, r.task_id, r.session_id, r.kind, r.failure_code, r.delivery_error, r.failed_at, t.project_id
FROM lado_plan_requests r
JOIN lado_tasks t ON t.id = r.task_id
WHERE r.failed_at >= sqlc.arg(from_at) AND r.failure_code <> 'replaced'
ORDER BY r.failed_at, r.id
LIMIT sqlc.arg(row_limit);

-- name: ListLadoSelfFailedPlanCritiques :many
SELECT c.id, c.session_id, c.attempt, c.failure_reason, c.finished_at, r.task_id, t.project_id
FROM lado_plan_critiques c
JOIN lado_plan_requests r ON r.id = c.request_id
JOIN lado_tasks t ON t.id = r.task_id
WHERE c.state = 'failed' AND c.finished_at >= sqlc.arg(from_at)
ORDER BY c.finished_at, c.id
LIMIT sqlc.arg(row_limit);

-- name: ListLadoSelfFailureAuditEvents :many
SELECT a.id, a.at, a.action, a.subject_kind, a.subject_id, a.payload_json,
    CAST(COALESCE(t.id, '') AS TEXT) AS task_id,
    CAST(COALESCE(t.project_id, '') AS TEXT) AS project_id
FROM lado_audit_events a
LEFT JOIN lado_tasks t ON t.id = json_extract(a.payload_json, '$.task')
WHERE a.action IN ('execution.timed_out', 'part.failed') AND a.at >= sqlc.arg(from_at)
ORDER BY a.at, a.id
LIMIT sqlc.arg(row_limit);

-- name: ListLadoSelfWorkerReports :many
SELECT r.id, r.session_id, r.project_id, r.state, r.note, r.created_at,
    CAST(COALESCE(e.task_id, '') AS TEXT) AS task_id
FROM reports r
LEFT JOIN lado_executions e ON e.session_id = r.session_id
WHERE r.state IN ('stuck', 'needs_input') AND r.created_at >= sqlc.arg(from_at)
ORDER BY r.created_at, r.id
LIMIT sqlc.arg(row_limit);

-- name: ListLadoSelfAccountLimits :many
SELECT w.session_id, w.task_id, w.limit_seen_at, w.limit_reset_at, t.project_id
FROM lado_session_watch w
JOIN lado_tasks t ON t.id = w.task_id
WHERE w.limit_state = 'limited' AND w.limit_seen_at >= sqlc.arg(from_at)
ORDER BY w.limit_seen_at, w.session_id
LIMIT sqlc.arg(row_limit);

-- name: ListLadoSelfStalls :many
SELECT w.session_id, w.task_id, w.stalled_at, w.stalls, t.project_id
FROM lado_session_watch w
JOIN lado_tasks t ON t.id = w.task_id
WHERE w.stall_state = 'stalled' AND w.stalled_at >= sqlc.arg(from_at)
ORDER BY w.stalled_at, w.session_id
LIMIT sqlc.arg(row_limit);

-- name: ListLadoSelfFailedAutomationRuns :many
SELECT r.id, r.automation_id, r.session_id, r.error_message, r.finished_at,
    a.display_name,
    CAST(COALESCE(a.project_id, '') AS TEXT) AS project_id
FROM automation_runs r
JOIN automations a ON a.id = r.automation_id
WHERE r.status = 'failed' AND r.finished_at >= sqlc.arg(from_at)
ORDER BY r.finished_at, r.id
LIMIT sqlc.arg(row_limit);

-- name: ListLadoSelfPRChecks :many
-- The checks of the open PRs of a project's sessions, with the LADO task of
-- the session when it runs one.
SELECT c.pr_url, c.name, c.commit_hash, c.status, p.session_id,
    CAST(COALESCE(e.task_id, '') AS TEXT) AS task_id
FROM pr_checks c
JOIN pr p ON p.url = c.pr_url
JOIN sessions s ON s.id = p.session_id
LEFT JOIN lado_executions e ON e.session_id = p.session_id
WHERE s.project_id = sqlc.arg(project_id) AND p.pr_state IN ('open', 'draft')
ORDER BY c.pr_url, c.name, c.commit_hash;
