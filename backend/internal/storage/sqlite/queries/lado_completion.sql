-- LADO fork: the completion check (issue #122, domain.LadoCompletionCheck).
-- Keep this file ASCII: sqlc 1.31 cuts a query after a non-ASCII character.

-- name: InsertLadoCompletionCheck :execrows
-- Adds a waiting check unless the execution and report have one already;
-- then nothing changes.
INSERT INTO lado_completion_checks (
    id, task_id, execution_session_id, report_id, reported_at, mode, role, part_id,
    heads_json, dirty_json, conditions_json, state, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'waiting', ?)
ON CONFLICT (execution_session_id, report_id) DO NOTHING;

-- name: GetLadoCompletionCheck :one
SELECT * FROM lado_completion_checks WHERE id = ?;

-- name: GetLadoCompletionCheckByReport :one
SELECT * FROM lado_completion_checks
WHERE execution_session_id = ? AND report_id = ?;

-- name: StartLadoCompletionJudge :execrows
-- Starts the next judge attempt of a waiting or judging check whose attempts
-- are still the count the caller read: the check is judging, the attempt
-- has no session yet, and the first start time stays.
UPDATE lado_completion_checks
SET state = 'judging',
    judge_attempts = judge_attempts + 1,
    judge_session_id = '',
    judge_model = sqlc.arg(judge_model),
    judge_effort = sqlc.arg(judge_effort),
    started_at = COALESCE(started_at, sqlc.arg(started_at))
WHERE lado_completion_checks.id = sqlc.arg(id)
  AND lado_completion_checks.state IN ('waiting', 'judging')
  AND lado_completion_checks.judge_attempts = sqlc.arg(attempts);

-- name: RecordLadoCompletionJudgeSession :execrows
-- Records the session of the judging check's current attempt, once.
UPDATE lado_completion_checks
SET judge_session_id = sqlc.arg(session_id),
    judge_sessions_json = json_insert(judge_sessions_json, '$[#]', sqlc.arg(session_id))
WHERE lado_completion_checks.id = sqlc.arg(id)
  AND lado_completion_checks.state = 'judging'
  AND lado_completion_checks.judge_attempts = sqlc.arg(attempt)
  AND lado_completion_checks.judge_session_id = '';

-- name: RecordLadoCompletionVerdict :execrows
-- Records the verdict of a judging check, with the state it leads to:
-- complete, incomplete, or escalated with its reason.
UPDATE lado_completion_checks
SET state = sqlc.arg(state),
    result = sqlc.arg(result),
    summary = sqlc.arg(summary),
    missing_json = sqlc.arg(missing_json),
    escalation = sqlc.arg(escalation),
    judged_at = sqlc.arg(judged_at)
WHERE lado_completion_checks.id = sqlc.arg(id)
  AND lado_completion_checks.state = 'judging';

-- name: SetLadoCompletionCheckState :execrows
-- Moves a check from the state the caller read to another, as a failed
-- judge, an escalation or an acceptance does, with the escalation it has
-- then; a null judged_at keeps its time.
UPDATE lado_completion_checks
SET state = sqlc.arg(to_state),
    escalation = sqlc.arg(escalation),
    judged_at = COALESCE(sqlc.narg(judged_at), judged_at)
WHERE lado_completion_checks.id = sqlc.arg(id)
  AND lado_completion_checks.state = sqlc.arg(from_state);

-- name: RateLadoCompletionCheck :execrows
-- Rates a judged check; a new rating replaces the old one.
UPDATE lado_completion_checks
SET rating = sqlc.arg(rating),
    rated_at = sqlc.arg(rated_at)
WHERE lado_completion_checks.id = sqlc.arg(id)
  AND lado_completion_checks.result <> '';

-- name: ListLadoCompletionChecksByTask :many
SELECT * FROM lado_completion_checks
WHERE task_id = ?
ORDER BY created_at, id;

-- name: ListLadoCompletionChecksBySession :many
SELECT * FROM lado_completion_checks
WHERE execution_session_id = ?
ORDER BY created_at, id;

-- name: ListLadoCompletionChecksSince :many
-- The checks created in [since, until).
SELECT * FROM lado_completion_checks
WHERE created_at >= sqlc.arg(since) AND created_at < sqlc.arg(until)
ORDER BY created_at, id;

-- name: ListOpenLadoCompletionChecks :many
-- The checks that wait for or are in their judgement, oldest first.
SELECT * FROM lado_completion_checks
WHERE state IN ('waiting', 'judging')
ORDER BY created_at, id;

-- name: GetLadoCompletionSettings :one
SELECT mode, parts, max_checks, mode_since, updated_at
FROM lado_completion_settings
WHERE id = 1;

-- name: UpsertLadoCompletionSettings :exec
INSERT INTO lado_completion_settings (id, mode, parts, max_checks, mode_since, updated_at)
VALUES (1, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET
    mode = excluded.mode,
    parts = excluded.parts,
    max_checks = excluded.max_checks,
    mode_since = excluded.mode_since,
    updated_at = excluded.updated_at;

-- name: LatestLadoDoneReport :one
-- The id and time of a session's newest done report.
SELECT id, created_at
FROM reports
WHERE session_id = ? AND state = 'done'
ORDER BY created_at DESC, id DESC
LIMIT 1;
