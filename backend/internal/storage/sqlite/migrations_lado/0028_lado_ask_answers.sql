-- LADO fork: what the Ask list did with a worker's question (issue #129,
-- domain.LadoAskAnswer).
--
-- The open questions are not stored: the Ask list works them out from the
-- reports, the conversation activities and messages and lado_relays at each
-- read. lado_ask_answers keeps only what those tables do not: an answer the
-- Ask list delivered (outcome answered) or a question the developer moved to
-- resolved without sending anything (outcome resolved, no answer). A record
-- closes the reports of its (session, ask key) up to its time. project_id and
-- session_id refer to AO's tables without a FOREIGN KEY or change trigger, so
-- the record outlives the session it answered.

-- +goose Up
CREATE TABLE lado_ask_answers (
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
CREATE INDEX lado_ask_answers_project ON lado_ask_answers (project_id, created_at);
CREATE INDEX lado_ask_answers_session ON lado_ask_answers (session_id, ask_key, created_at);

-- +goose Down
DROP TABLE lado_ask_answers;
