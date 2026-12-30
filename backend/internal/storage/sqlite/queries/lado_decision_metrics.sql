-- LADO fork: the records the developer's decision metrics read (issue #280).
-- Every read is of records LADO and AO already keep; service/ladodecision
-- derives the metrics at request time and stores nothing.

-- name: ListLadoDecisionPlanApprovals :many
-- Plan approvals made in a period, with the project of their task, when
-- their revision was made and the approval bundle that approved them ('' for
-- none).
SELECT a.id, t.project_id, a.approved_at, r.created_at AS revision_created_at,
    COALESCE(i.bundle_id, '') AS bundle_id
FROM lado_plan_approvals a
JOIN lado_tasks t ON t.id = a.task_id
JOIN lado_plan_revisions r ON r.id = a.revision_id
LEFT JOIN lado_approval_bundle_items i ON i.approval_id = a.id
WHERE a.approved_at >= sqlc.arg(from_at) AND a.approved_at < sqlc.arg(to_at)
ORDER BY a.approved_at, a.id;

-- name: ListLadoDecisionIntegrationApprovals :many
-- Integration approvals made in a period, with the project of their task and
-- when their execution's head first passed verification.
SELECT a.id, t.project_id, a.approved_at, tm.verified_at
FROM lado_integration_approvals a
JOIN lado_executions e ON e.session_id = a.execution_session_id
JOIN lado_tasks t ON t.id = e.task_id
LEFT JOIN lado_execution_timings tm ON tm.session_id = a.execution_session_id
WHERE a.approved_at >= sqlc.arg(from_at) AND a.approved_at < sqlc.arg(to_at)
ORDER BY a.approved_at, a.id;

-- name: ListLadoDecisionAskAnswers :many
-- Answers the Ask list delivered in a period, and the earlier records of the
-- same questions: a question's asking time counts from its previous record.
SELECT a.id, a.project_id, a.session_id, a.ask_key, a.kind, a.outcome, a.created_at
FROM lado_ask_answers a
WHERE a.created_at < sqlc.arg(to_at)
  AND EXISTS (
    SELECT 1 FROM lado_ask_answers b
    WHERE b.session_id = a.session_id AND b.ask_key = a.ask_key AND b.outcome = 'answered'
      AND b.created_at >= sqlc.arg(from_at) AND b.created_at < sqlc.arg(to_at)
  )
ORDER BY a.created_at, a.id;

-- name: ListLadoDecisionNeedsInputReports :many
-- The needs_input reports of the given sessions made before a time.
SELECT session_id, note, created_at
FROM reports
WHERE session_id IN (sqlc.slice('session_ids')) AND state = 'needs_input' AND created_at < sqlc.arg(to_at)
ORDER BY created_at, id;

-- name: ListLadoDecisionChatRequests :many
-- When the given sessions' chat requests with the given ids were made.
SELECT c.session_id, act.request_id, act.created_at
FROM conversations c
JOIN conversation_activities act ON act.conversation_id = c.id
WHERE c.session_id IN (sqlc.slice('session_ids')) AND act.request_id IN (sqlc.slice('request_ids'))
ORDER BY act.created_at, act.id;

-- name: ListLadoDecisionReportQuestions :many
-- When the given report questions were asked.
SELECT id, created_at
FROM lado_report_questions
WHERE id IN (sqlc.slice('ids'));

-- name: ListLadoDecisionDBChangeRequests :many
-- The developer's requests to apply a PR's database changes in a period,
-- with their run's project and creation, and when the presence proof the
-- request used was used.
SELECT e.at, r.id AS run_id, r.project_id, r.created_at AS run_created_at, p.used_at
FROM lado_audit_events e
JOIN lado_db_change_runs r ON r.id = json_extract(e.payload_json, '$.run')
LEFT JOIN lado_presence_proofs p ON p.nonce = json_extract(e.payload_json, '$.proof')
WHERE e.subject_kind = 'execution' AND e.action = 'lado.db_change_requested'
  AND e.at >= sqlc.arg(from_at) AND e.at < sqlc.arg(to_at)
ORDER BY e.at, e.id;

-- name: ListLadoDecisionHandled :many
-- The decision records the "my turn" list recorded as handled from a time on.
SELECT subject_kind, subject_id
FROM lado_audit_events
WHERE subject_kind IN ('plan_approval', 'integration_approval', 'ask_answer', 'db_change_run')
  AND action = 'my_turn.handled' AND at >= sqlc.arg(from_at)
ORDER BY id;

-- name: ListLadoDecisionUserMessages :many
-- The developer's chat messages in a period in LADO mode projects: user
-- messages from a human or sent in the developer's name, leaving out the
-- answers the Ask list sent (their text starts with one of its head lines,
-- passed as LIKE prefix patterns). Only the start of the text is read.
SELECT m.created_at, CAST(substr(m.text, 1, 400) AS TEXT) AS text
FROM conversation_messages AS m
JOIN conversations AS c ON c.id = m.conversation_id
WHERE c.scope IN ('session', 'project')
  AND c.project_id IN (SELECT project_id FROM lado_project_settings WHERE lado_mode = 1)
  AND m.role = 'user'
  AND (m.origin = 'human' OR m.authored_by_user = 1)
  AND m.text NOT LIKE sqlc.arg(ask_answer_pattern)
  AND m.text NOT LIKE sqlc.arg(ask_answer_pattern_en)
  AND m.created_at >= sqlc.arg(from_at) AND m.created_at < sqlc.arg(to_at)
ORDER BY m.created_at, m.sequence;
