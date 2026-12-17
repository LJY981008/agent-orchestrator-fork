-- LADO fork: questions that do not block the work (issue #191,
-- domain.LadoReportQuestion).
--
-- A LADO worker adds them to its done report with
-- `ao report --done --question "..."`. lado_report_questions keeps each
-- question as written, in the same transaction as its report. A question is
-- open until lado_ask_answers holds a record for its key 'rq:' || id: the
-- developer's answer (it went to the orchestrator as a notice) or a move to
-- resolved. project_id, session_id and report_id refer to AO's tables without
-- a FOREIGN KEY, as in 0028, so the question outlives its session.
--
-- lado_ask_answers is made again (SQLite cannot change a CHECK) so its kind
-- takes 'report_question'. Its rows and both indexes stay as they were.

-- +goose Up
CREATE TABLE lado_report_questions (
    id         TEXT PRIMARY KEY NOT NULL CHECK (id <> ''),
    report_id  TEXT NOT NULL CHECK (report_id <> ''),
    project_id TEXT NOT NULL CHECK (project_id <> ''),
    session_id TEXT NOT NULL CHECK (session_id <> ''),
    task_id    TEXT NOT NULL DEFAULT '',
    issue      INTEGER NOT NULL DEFAULT 0 CHECK (issue >= 0),
    position   INTEGER NOT NULL CHECK (position >= 0),
    question   TEXT NOT NULL CHECK (question <> ''),
    created_at TIMESTAMP NOT NULL
);
CREATE INDEX lado_report_questions_project ON lado_report_questions (project_id, created_at);
CREATE INDEX lado_report_questions_session ON lado_report_questions (session_id, question);

CREATE TABLE lado_ask_answers_new (
    id         TEXT PRIMARY KEY NOT NULL CHECK (id <> ''),
    project_id TEXT NOT NULL CHECK (project_id <> ''),
    session_id TEXT NOT NULL CHECK (session_id <> ''),
    ask_key    TEXT NOT NULL CHECK (ask_key <> ''),
    kind       TEXT NOT NULL CHECK (kind IN ('needs_input', 'chat_approval', 'chat_input', 'report_question')),
    outcome    TEXT NOT NULL CHECK (outcome IN ('answered', 'resolved')),
    task_id    TEXT NOT NULL DEFAULT '',
    issue      INTEGER NOT NULL DEFAULT 0 CHECK (issue >= 0),
    question   TEXT NOT NULL DEFAULT '',
    answer     TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL,
    CHECK (outcome = 'answered' OR answer = '')
);
INSERT INTO lado_ask_answers_new (id, project_id, session_id, ask_key, kind, outcome, task_id, issue, question, answer, created_at)
SELECT id, project_id, session_id, ask_key, kind, outcome, task_id, issue, question, answer, created_at FROM lado_ask_answers;
DROP TABLE lado_ask_answers;
ALTER TABLE lado_ask_answers_new RENAME TO lado_ask_answers;
CREATE INDEX lado_ask_answers_project ON lado_ask_answers (project_id, created_at);
CREATE INDEX lado_ask_answers_session ON lado_ask_answers (session_id, ask_key, created_at);

-- +goose Down
CREATE TABLE lado_ask_answers_old (
    id         TEXT PRIMARY KEY NOT NULL CHECK (id <> ''),
    project_id TEXT NOT NULL CHECK (project_id <> ''),
    session_id TEXT NOT NULL CHECK (session_id <> ''),
    ask_key    TEXT NOT NULL CHECK (ask_key <> ''),
    kind       TEXT NOT NULL CHECK (kind IN ('needs_input', 'chat_approval', 'chat_input')),
    outcome    TEXT NOT NULL CHECK (outcome IN ('answered', 'resolved')),
    task_id    TEXT NOT NULL DEFAULT '',
    issue      INTEGER NOT NULL DEFAULT 0 CHECK (issue >= 0),
    question   TEXT NOT NULL DEFAULT '',
    answer     TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL,
    CHECK (outcome = 'answered' OR answer = '')
);
INSERT INTO lado_ask_answers_old (id, project_id, session_id, ask_key, kind, outcome, task_id, issue, question, answer, created_at)
SELECT id, project_id, session_id, ask_key, kind, outcome, task_id, issue, question, answer, created_at FROM lado_ask_answers
WHERE kind <> 'report_question';
DROP TABLE lado_ask_answers;
ALTER TABLE lado_ask_answers_old RENAME TO lado_ask_answers;
CREATE INDEX lado_ask_answers_project ON lado_ask_answers (project_id, created_at);
CREATE INDEX lado_ask_answers_session ON lado_ask_answers (session_id, ask_key, created_at);

DROP TABLE lado_report_questions;
