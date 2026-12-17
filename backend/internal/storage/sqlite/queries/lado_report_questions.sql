-- LADO fork: questions that do not block the work (issue #191,
-- docs/LJY-PRD/TDD.md). A LADO worker adds them to its done report; a
-- question stays open until lado_ask_answers holds a record for its key
-- 'rq:' || id.

-- name: InsertLadoReportQuestion :execrows
-- Adds a question unless the session already has an open question with the
-- same text, so a worker that reports done again with the same question does
-- not add it twice.
INSERT INTO lado_report_questions (id, report_id, project_id, session_id, task_id, issue, position, question, created_at)
SELECT sqlc.arg(id), sqlc.arg(report_id), sqlc.arg(project_id), sqlc.arg(session_id), sqlc.arg(task_id),
       sqlc.arg(issue), sqlc.arg(position), sqlc.arg(question), sqlc.arg(created_at)
WHERE NOT EXISTS (
    SELECT 1 FROM lado_report_questions AS q
    WHERE q.session_id = sqlc.arg(session_id) AND q.question = sqlc.arg(question)
      AND NOT EXISTS (
          SELECT 1 FROM lado_ask_answers AS a
          WHERE a.session_id = q.session_id AND a.ask_key = 'rq:' || q.id
      )
);

-- name: ListOpenLadoReportQuestions :many
-- The open questions of a project, oldest first.
SELECT q.* FROM lado_report_questions AS q
WHERE q.project_id = sqlc.arg(project_id)
  AND NOT EXISTS (
      SELECT 1 FROM lado_ask_answers AS a
      WHERE a.session_id = q.session_id AND a.ask_key = 'rq:' || q.id
  )
ORDER BY q.created_at, q.position, q.id;

-- name: GetLadoReportQuestion :one
SELECT * FROM lado_report_questions WHERE id = ?;
