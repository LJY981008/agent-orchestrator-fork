-- LADO fork: rule change proposals (issue #125, HAR-006). Keep this file
-- ASCII: sqlc locates its edits by byte offset.

-- name: GetLadoRuleProposalSettings :one
SELECT settings_json FROM lado_rule_proposal_settings
WHERE id = 1;

-- name: UpsertLadoRuleProposalSettings :exec
INSERT INTO lado_rule_proposal_settings (id, settings_json, updated_at)
VALUES (1, ?, ?)
ON CONFLICT (id) DO UPDATE SET
    settings_json = excluded.settings_json,
    updated_at    = excluded.updated_at;

-- name: InsertLadoRuleProposal :exec
INSERT INTO lado_rule_proposals (
    id, project_id, kind, state, proposal_key, scope, scope_id, name, category, instruction,
    enforcement, target_rule_id, target_version, evidence_json, critiques_json, related_json,
    run_id, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetLadoRuleProposal :one
SELECT * FROM lado_rule_proposals
WHERE id = ?;

-- An empty state or project matches every row.
-- name: ListLadoRuleProposals :many
SELECT * FROM lado_rule_proposals
WHERE (CAST(sqlc.arg(state) AS TEXT) = '' OR state = CAST(sqlc.arg(state) AS TEXT))
  AND (CAST(sqlc.arg(project_id) AS TEXT) = '' OR project_id = CAST(sqlc.arg(project_id) AS TEXT))
ORDER BY created_at DESC, rowid DESC
LIMIT sqlc.arg(row_limit);

-- Only a pending proposal moves; zero rows means it is not pending.
-- name: TransitionLadoRuleProposal :execrows
UPDATE lado_rule_proposals
SET state = sqlc.arg(state),
    decided_at = sqlc.arg(decided_at),
    decided_actor = sqlc.arg(decided_actor),
    decision_reason = sqlc.arg(decision_reason),
    rule_id = sqlc.arg(rule_id)
WHERE id = sqlc.arg(id) AND state = 'pending';

-- name: InsertLadoRuleProposalRun :exec
INSERT INTO lado_rule_proposal_runs (id, project_id, run_trigger, state, started_at)
VALUES (?, ?, ?, 'running', ?);

-- Only a running run finishes; zero rows means it is not running.
-- name: FinishLadoRuleProposalRun :execrows
UPDATE lado_rule_proposal_runs
SET state = sqlc.arg(state),
    reason = sqlc.arg(reason),
    calls = sqlc.arg(calls),
    signals = sqlc.arg(signals),
    signals_sha256 = sqlc.arg(signals_sha256),
    prs = sqlc.arg(prs),
    candidates = sqlc.arg(candidates),
    proposed = sqlc.arg(proposed),
    refuted_json = sqlc.arg(refuted_json),
    error = sqlc.arg(error),
    finished_at = sqlc.arg(finished_at)
WHERE id = sqlc.arg(id) AND state = 'running';

-- name: GetLadoRuleProposalRun :one
SELECT * FROM lado_rule_proposal_runs
WHERE id = ?;

-- An empty project matches every row.
-- name: ListLadoRuleProposalRuns :many
SELECT * FROM lado_rule_proposal_runs
WHERE CAST(sqlc.arg(project_id) AS TEXT) = '' OR project_id = CAST(sqlc.arg(project_id) AS TEXT)
ORDER BY started_at DESC, rowid DESC
LIMIT sqlc.arg(row_limit);

-- The project's last run that judged its signals. A failed or interrupted run
-- judged nothing, so the next scheduled run tries the same signals again.
-- name: GetLastJudgedLadoRuleProposalRun :one
SELECT * FROM lado_rule_proposal_runs
WHERE project_id = ?
  AND state IN ('done', 'nothing_to_do')
  AND signals_sha256 <> ''
ORDER BY finished_at DESC, rowid DESC
LIMIT 1;

-- name: GetRunningLadoRuleProposalRun :one
SELECT * FROM lado_rule_proposal_runs
WHERE state = 'running'
ORDER BY started_at DESC, rowid DESC
LIMIT 1;

-- The runs that called the agent, which count toward maxRunsPerDay.
-- name: CountLadoRuleProposalRunsSince :one
SELECT COUNT(*) FROM lado_rule_proposal_runs
WHERE calls > 0 AND started_at >= sqlc.arg(since);

-- name: FailRunningLadoRuleProposalRuns :execrows
UPDATE lado_rule_proposal_runs
SET state = 'failed',
    reason = sqlc.arg(reason),
    finished_at = sqlc.arg(finished_at)
WHERE state = 'running';

-- A rule that does not exist is skipped; the later of two times is kept.
-- name: UpsertLadoRuleProposalHit :execrows
INSERT INTO lado_rule_proposal_hits (rule_id, last_hit_at, hit_count)
SELECT lado_rules.id, sqlc.arg(at), 1 FROM lado_rules
WHERE lado_rules.id = sqlc.arg(rule_id)
ON CONFLICT (rule_id) DO UPDATE SET
    last_hit_at = CASE
        WHEN excluded.last_hit_at > lado_rule_proposal_hits.last_hit_at THEN excluded.last_hit_at
        ELSE lado_rule_proposal_hits.last_hit_at
    END,
    hit_count = lado_rule_proposal_hits.hit_count + 1;

-- name: ListLadoRuleProposalHits :many
SELECT * FROM lado_rule_proposal_hits
ORDER BY rule_id;

-- Materials. The verification rows of the project's executions; the store
-- keeps each PR whose latest verification is in the window. The times are
-- compared in Go: older rows may hold another text format.
-- name: ListLadoRuleProposalVerifiedPRs :many
SELECT v.pr_url, e.task_id, t.project_id, v.computed_at
FROM lado_verifications v
JOIN lado_executions e ON e.session_id = v.execution_session_id
JOIN lado_tasks t ON t.id = e.task_id
WHERE t.project_id = sqlc.arg(project_id)
ORDER BY v.pr_url;

-- name: ListLadoRuleProposalFailures :many
SELECT v.pr_url, e.task_id, v.head_sha, v.content_json, v.computed_at
FROM lado_verifications v
JOIN lado_executions e ON e.session_id = v.execution_session_id
JOIN lado_tasks t ON t.id = e.task_id
WHERE t.project_id = sqlc.arg(project_id) AND v.outcome = 'fail'
ORDER BY v.pr_url, v.computed_at;

-- Every comment of the PRs, bots and AO's reviewer included: the store picks
-- each thread's first comment by (created_at, rowid) and then leaves out a
-- thread a bot or AO's reviewer started. AO's reviewer posts as the PR's
-- author, so is_bot is 0; its comments belong to a review run, the test
-- pr.sql uses to tell them from a person's. The comment id is never compared
-- as text: GitHub's are opaque node ids.
-- name: ListLadoRuleProposalComments :many
SELECT CAST(c.rowid AS INTEGER) AS comment_rowid, c.pr_url, c.comment_id, c.thread_id, c.author,
    c.file, c.line, c.body, c.url, c.resolved, c.is_bot, c.created_at,
    CAST(EXISTS (
        SELECT 1
        FROM review_run
        WHERE c.review_id != ''
          AND review_run.github_review_id != ''
          AND review_run.github_review_id = c.review_id
    ) AS INTEGER) AS ao_review
FROM pr_comment c
WHERE c.pr_url IN (sqlc.slice('pr_urls'));

-- name: ListLadoRuleProposalPlanNotes :many
SELECT r.task_id, r.note, r.requested_at
FROM lado_plan_requests r
JOIN lado_tasks t ON t.id = r.task_id
WHERE t.project_id = sqlc.arg(project_id) AND r.note <> ''
ORDER BY r.requested_at;
