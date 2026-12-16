-- LADO fork: the facts of the review, verification and parallel efficiency
-- metrics of a project (issue #126, docs/LJY-PRD/TDD.md section 5.11). They
-- read the records LADO and AO keep; nothing here writes. Keep this file
-- ASCII: sqlc 1.31 cuts a query after a non-ASCII character. A time computed
-- by an aggregate or a subquery has no declared type, so the driver returns
-- it as text: those columns are cast to TEXT, empty for none, and the store
-- parses them.

-- name: ListLadoMetricsExecutions :many
-- The top-level executions (an empty role or integration) of the project's tasks
-- started since a time, newest first, with their task, the plan revision of
-- their queue entry's approval and their settlement.
SELECT e.session_id, e.task_id, e.queue_entry_id, e.role,
    CAST(COALESCE(a.revision_id, e.plan_revision_id) AS TEXT) AS revision_id,
    CAST(COALESCE(t.issue_ref, '') AS TEXT) AS issue_ref, t.issue_repo, t.cancelled_at,
    e.started_at, e.base_remote, e.base_branch, e.settled_at, e.settled_pr_url, e.settled_pr_state
FROM lado_executions e
JOIN lado_tasks t ON t.id = e.task_id
LEFT JOIN lado_queue_entries q ON q.id = e.queue_entry_id
LEFT JOIN lado_plan_approvals a ON a.id = q.plan_approval_id
WHERE t.project_id = sqlc.arg(project_id)
  AND e.role IN ('', 'integration')
  AND e.started_at >= sqlc.arg(since)
ORDER BY e.started_at DESC, e.session_id DESC
LIMIT sqlc.arg(max_rows);

-- name: ListLadoTaskPlanRevisions :many
-- The queue entries of the given tasks with the plan revision each approval
-- approved, in the order they were queued.
SELECT q.task_id, q.id, q.enqueued_at, a.revision_id
FROM lado_queue_entries q
JOIN lado_plan_approvals a ON a.id = q.plan_approval_id
WHERE q.task_id IN (sqlc.slice('task_ids'))
ORDER BY q.task_id, q.enqueued_at, q.id;

-- name: ListLadoMetricsPRs :many
-- The PRs of the given executions: the tracked PRs that were not replaced
-- (a replaced PR is neither rejected nor abandoned), and for an execution
-- without tracked PRs its session's newest PR, settled as the execution
-- settled it.
SELECT x.execution_session_id AS session_id, p.url, p.number, p.title, p.pr_state, p.merge_commit_sha,
    p.merged_at_provider, p.target_branch, p.provider, p.host, p.repo,
    CAST(1 AS INTEGER) AS tracked, x.position, x.settled_pr_state
FROM lado_execution_prs x
JOIN pr p ON p.url = x.pr_url
WHERE x.execution_session_id IN (sqlc.slice('tracked_session_ids'))
  AND x.replaced_at IS NULL
UNION ALL
SELECT e.session_id, p.url, p.number, p.title, p.pr_state, p.merge_commit_sha,
    p.merged_at_provider, p.target_branch, p.provider, p.host, p.repo,
    CAST(0 AS INTEGER), CAST(0 AS INTEGER),
    CASE WHEN e.settled_pr_url = p.url THEN e.settled_pr_state ELSE '' END
FROM lado_executions e
JOIN pr p ON p.session_id = e.session_id
WHERE e.session_id IN (sqlc.slice('session_ids'))
  AND NOT EXISTS (SELECT 1 FROM lado_execution_prs t WHERE t.execution_session_id = e.session_id)
  AND NOT EXISTS (
        SELECT 1 FROM pr newer
        WHERE newer.session_id = p.session_id
          AND (newer.updated_at > p.updated_at OR (newer.updated_at = p.updated_at AND newer.url > p.url))
    )
ORDER BY 1, 13, 2;

-- name: ListLadoVerificationsForExecutions :many
-- The last verification record of each head of the given executions, with
-- the first command run on the head and its first recorded fail: the store
-- takes the first of them, else the computation time, as when LADO first
-- saw the head.
SELECT v.execution_session_id, v.head_sha, v.pr_url, v.outcome, v.content_json, v.computed_at,
    CAST(COALESCE((
        SELECT MIN(c.started_at) FROM lado_check_runs c
        WHERE c.execution_session_id = v.execution_session_id AND c.head_sha = v.head_sha
    ), '') AS TEXT) AS first_check_at,
    CAST(COALESCE((
        SELECT MIN(f.failed_at) FROM lado_verify_item_fails f
        WHERE f.execution_session_id = v.execution_session_id AND f.head_sha = v.head_sha
    ), '') AS TEXT) AS first_fail_at
FROM lado_verifications v
WHERE v.execution_session_id IN (sqlc.slice('session_ids'))
ORDER BY v.execution_session_id, v.computed_at, v.head_sha;

-- name: ListReviewRunsForSessions :many
-- The AO review runs of the given sessions, oldest first.
SELECT id, session_id, pr_url, target_sha, status, verdict, github_review_id, created_at
FROM review_run
WHERE session_id IN (sqlc.slice('session_ids'))
ORDER BY session_id, created_at, id;

-- name: ListLadoRelaysForTasks :many
-- The delivered orchestrator relays of the given tasks, oldest first.
SELECT id, task_id, worker_session_id, worker_role, part_id, created_at, delivered_at
FROM lado_relays
WHERE task_id IN (sqlc.slice('task_ids'))
  AND state = 'delivered'
ORDER BY task_id, delivered_at, id;

-- name: ListLadoIntegrationAuditEvents :many
-- The integration approvals and revocations of the given executions, in the
-- order they happened. The audit events are never updated, unlike the
-- approval rows a renewal overwrites.
SELECT id, subject_id, action, at, payload_json
FROM lado_audit_events
WHERE subject_kind = 'execution'
  AND subject_id IN (sqlc.slice('session_ids'))
  AND action IN ('integration.approved', 'integration.revoked')
ORDER BY at, id;

-- name: ListLadoPRReviewComments :many
-- The comments AO keeps for the given PRs, oldest first.
SELECT pr_url, comment_id, thread_id, review_id, author, body, is_bot, created_at
FROM pr_comment
WHERE pr_url IN (sqlc.slice('pr_urls'))
ORDER BY pr_url, created_at, comment_id;

-- name: ListLadoMetricsPartRuns :many
-- The parts runs of the project's tasks whose parts started since a time,
-- newest first.
SELECT q.id, q.task_id, q.parts_started_at
FROM lado_queue_entries q
JOIN lado_part_runs r ON r.queue_entry_id = q.id
WHERE q.project_id = sqlc.arg(project_id)
  AND q.parts_started_at IS NOT NULL
  AND q.parts_started_at >= sqlc.arg(since)
ORDER BY q.parts_started_at DESC, q.id DESC
LIMIT sqlc.arg(max_rows);

-- name: ListLadoMetricsTaskParts :many
-- The parts of the given parts runs in their order.
SELECT queue_entry_id, part_id, phase, state, session_id, updated_at
FROM lado_task_parts
WHERE queue_entry_id IN (sqlc.slice('entry_ids'))
ORDER BY queue_entry_id, position, part_id;

-- name: ListLadoMetricsWorkers :many
-- Every execution of any role of the project's tasks started since a time,
-- newest first, with its session's times, its first done report, the
-- verification loop's times, its first integration approval and its last
-- activity.
SELECT e.session_id, e.task_id, e.queue_entry_id, e.role, e.part_id, e.started_at, e.settled_at, e.settled_pr_state,
    CAST(CASE WHEN s.id IS NULL THEN 0 ELSE 1 END AS INTEGER) AS session_found,
    CAST(COALESCE(s.is_terminated, 0) AS INTEGER) AS session_terminated,
    s.created_at AS session_created_at, s.first_signal_at,
    CAST(COALESCE((
        SELECT MIN(r.created_at) FROM reports r
        WHERE r.session_id = e.session_id AND r.state = 'done'
    ), '') AS TEXT) AS first_done_at,
    tm.pr_seen_at, CAST(COALESCE(tm.pr_seen_estimated, 0) AS INTEGER) AS pr_seen_estimated,
    tm.verified_at, CAST(COALESCE(tm.verified_estimated, 0) AS INTEGER) AS verified_estimated,
    CAST(COALESCE((
        SELECT MIN(ev.at) FROM lado_audit_events ev
        WHERE ev.subject_kind = 'execution' AND ev.subject_id = e.session_id AND ev.action = 'integration.approved'
    ), '') AS TEXT) AS first_approved_at,
    m.last_activity_at
FROM lado_executions e
JOIN lado_tasks t ON t.id = e.task_id
LEFT JOIN sessions s ON s.id = e.session_id
LEFT JOIN lado_execution_timings tm ON tm.session_id = e.session_id
LEFT JOIN lado_session_metrics m ON m.session_id = e.session_id
WHERE t.project_id = sqlc.arg(project_id)
  AND e.started_at >= sqlc.arg(since)
ORDER BY e.started_at DESC, e.session_id DESC
LIMIT sqlc.arg(max_rows);

-- name: ListLadoPartAuditEvents :many
-- The audit events of the given parts runs that time their parts, in the
-- order they happened, with the part each names.
SELECT subject_id, at, action,
    CAST(CASE WHEN json_valid(payload_json)
        THEN COALESCE(json_extract(payload_json, '$.part'), '') ELSE '' END AS TEXT) AS part
FROM lado_audit_events
WHERE subject_kind = 'queue_entry'
  AND subject_id IN (sqlc.slice('entry_ids'))
  AND action IN ('parts.started', 'part.dispatched', 'part.merged', 'integration.dispatched')
ORDER BY at, id;

-- name: CountLadoRevokedIntegrationsByReason :many
-- The integration approvals of the project's executions revoked since a
-- time, by the reason the revocation recorded.
SELECT CAST(CASE WHEN json_valid(ev.payload_json)
        THEN COALESCE(json_extract(ev.payload_json, '$.reason'), '') ELSE '' END AS TEXT) AS reason,
    CAST(COUNT(*) AS INTEGER) AS revoked
FROM lado_audit_events ev
JOIN lado_executions e ON e.session_id = ev.subject_id
JOIN lado_tasks t ON t.id = e.task_id
WHERE ev.subject_kind = 'execution'
  AND ev.action = 'integration.revoked'
  AND t.project_id = sqlc.arg(project_id)
  AND ev.at >= sqlc.arg(since)
GROUP BY 1
ORDER BY 1;

-- name: CountLadoQueueEntriesWaitingForOverlap :one
-- The project's open queue entries that wait now for another task's files.
SELECT CAST(COUNT(*) AS INTEGER) AS waiting
FROM lado_queue_entries
WHERE project_id = sqlc.arg(project_id)
  AND waiting_reason = 'paths_overlap'
  AND dispatched_session_id IS NULL AND failed_at IS NULL AND superseded_at IS NULL
  AND cancelled_at IS NULL;

-- name: CountLadoTaskPartsWaitingForOverlap :one
-- The parts of the project's parts runs in progress that wait now for a
-- sibling part's files.
SELECT CAST(COUNT(*) AS INTEGER) AS waiting
FROM lado_task_parts p
JOIN lado_part_runs r ON r.queue_entry_id = p.queue_entry_id
JOIN lado_queue_entries q ON q.id = p.queue_entry_id
WHERE q.project_id = sqlc.arg(project_id)
  AND p.waiting_reason = 'part_overlap'
  AND q.parts_started_at IS NOT NULL
  AND q.dispatched_session_id IS NULL AND q.failed_at IS NULL
  AND q.superseded_at IS NULL AND q.cancelled_at IS NULL;
