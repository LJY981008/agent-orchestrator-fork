-- LADO fork: the Ask list (issue #129, docs/LJY-PRD/TDD.md). The open
-- questions are worked out from these reads at each request; only the
-- records of lado_ask_answers are written. The LIKE 'lado:%' filters are a
-- coarse cut: the store keeps only the sessions
-- domain.IsLadoAskWorkerClientRequestID accepts.

-- name: InsertLadoAskAnswer :exec
INSERT INTO lado_ask_answers (id, project_id, session_id, ask_key, kind, outcome, task_id, issue, question, answer, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListLadoAskAnswersByProject :many
-- The records of a project since a time, newest first.
SELECT * FROM lado_ask_answers
WHERE project_id = sqlc.arg(project_id) AND created_at >= sqlc.arg(since)
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(row_limit);

-- name: ListLadoAskAnswersBySession :many
-- Every record of a session, oldest first.
SELECT * FROM lado_ask_answers
WHERE session_id = ?
ORDER BY created_at, id;

-- name: ListLadoAskSessions :many
-- The LADO worker sessions of a project that are alive or changed since a
-- time.
SELECT id, project_id, display_name, harness, client_request_id, activity_state, is_terminated, created_at, updated_at
FROM sessions
WHERE project_id = sqlc.arg(project_id)
  AND kind = 'worker'
  AND client_request_id LIKE 'lado:%'
  AND (is_terminated = 0 OR updated_at >= sqlc.arg(since))
ORDER BY created_at, id;

-- name: ListLadoAskReports :many
-- The needs_input and progress reports of a project's LADO worker sessions
-- since a time, oldest first, with the session's client request id.
SELECT sqlc.embed(r), s.client_request_id
FROM reports AS r
JOIN sessions AS s ON s.id = r.session_id
WHERE r.project_id = sqlc.arg(project_id)
  AND r.created_at >= sqlc.arg(since)
  AND r.state IN ('needs_input', 'checkpoint', 'stuck', 'done')
  AND s.kind = 'worker'
  AND s.client_request_id LIKE 'lado:%'
ORDER BY r.created_at, r.id;

-- name: ListLadoAskPendingRequests :many
-- The pending approval and input requests of the chats of a project's LADO
-- worker sessions, oldest first, with the session they belong to.
SELECT sqlc.embed(a), s.id AS ask_session_id, s.client_request_id
FROM conversation_activities AS a
JOIN conversations AS c ON c.id = a.conversation_id
JOIN sessions AS s ON s.id = c.session_id
WHERE c.scope = 'session'
  AND s.project_id = sqlc.arg(project_id)
  AND s.kind = 'worker'
  AND s.client_request_id LIKE 'lado:%'
  AND a.kind IN ('approval', 'user_input')
  AND a.status = 'pending'
ORDER BY a.created_at, a.id;

-- name: ListLadoAskRelaysDelivered :many
-- The relays of a project that reached their worker since a time, oldest
-- first.
SELECT worker_session_id, delivered_at
FROM lado_relays
WHERE project_id = sqlc.arg(project_id)
  AND state = 'delivered'
  AND delivered_at >= sqlc.arg(since)
ORDER BY delivered_at, id;

-- name: LatestLadoAskUserMessageAt :one
-- When the developer last wrote to a session's chat: a user message from a
-- human or one sent in the developer's name, leaving out the answers the Ask
-- list sent itself (their text starts with one of its head lines, which the
-- caller passes as LIKE prefix patterns: the heads are not ASCII and hold
-- no LIKE wildcard).
SELECT m.created_at
FROM conversation_messages AS m
JOIN conversations AS c ON c.id = m.conversation_id
WHERE c.scope = 'session'
  AND c.session_id = sqlc.arg(session_id)
  AND m.role = 'user'
  AND (m.origin = 'human' OR m.authored_by_user = 1)
  AND m.text NOT LIKE sqlc.arg(ask_answer_pattern)
  AND m.text NOT LIKE sqlc.arg(ask_answer_pattern_en)
ORDER BY m.created_at DESC, m.sequence DESC
LIMIT 1;

-- name: CountLadoAskAnswersOfKey :one
-- How many records a session's question has (#191): a report question takes
-- one record at most.
SELECT COUNT(*) FROM lado_ask_answers
WHERE session_id = ? AND ask_key = ?;
