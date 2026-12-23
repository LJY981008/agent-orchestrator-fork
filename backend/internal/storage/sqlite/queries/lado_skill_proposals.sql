-- LADO fork: skill proposals (issue #237, migrations_lado/0044). Keep this
-- file ASCII: sqlc locates its edits by byte offset.

-- name: GetLadoSkillProposalSettings :one
SELECT * FROM lado_skill_proposal_settings
WHERE project_id = ?;

-- name: UpsertLadoSkillProposalSettings :exec
INSERT INTO lado_skill_proposal_settings (
    project_id, enabled, window_days, min_tasks, min_reports, min_notes, max_proposals,
    interval_hours, max_runs_per_day, max_input_kib, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (project_id) DO UPDATE SET
    enabled          = excluded.enabled,
    window_days      = excluded.window_days,
    min_tasks        = excluded.min_tasks,
    min_reports      = excluded.min_reports,
    min_notes        = excluded.min_notes,
    max_proposals    = excluded.max_proposals,
    interval_hours   = excluded.interval_hours,
    max_runs_per_day = excluded.max_runs_per_day,
    max_input_kib    = excluded.max_input_kib,
    updated_at       = excluded.updated_at;

-- name: CountPendingLadoSkillProposalTarget :one
SELECT COUNT(*) FROM lado_skill_proposals
WHERE project_id = ? AND target_key = ? AND state = 'pending';

-- A new proposal is pending, so it has no decision and no filing yet.
-- name: InsertLadoSkillProposal :exec
INSERT INTO lado_skill_proposals (
    id, project_id, run_id, kind, state, target_key, repo, other_repos, skill, title, feature, reason,
    outline_json, folders_json, evidence_json, signals_json, created_at
) VALUES (?, ?, ?, ?, 'pending', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetLadoSkillProposal :one
SELECT * FROM lado_skill_proposals
WHERE id = ?;

-- The pending proposals first, newest first, then the decided ones by when
-- they were decided, the latest first.
-- name: ListLadoSkillProposals :many
SELECT * FROM lado_skill_proposals
WHERE project_id = ?
ORDER BY (state = 'pending') DESC, decided_at DESC, created_at DESC, rowid DESC;

-- Approved proposals whose task waits for LADO to request its plan, of every
-- project, oldest first. A proposal whose task was deleted (task_id NULL)
-- is one of them, so the caller can see it went.
-- name: ListLadoSkillProposalsToFollow :many
SELECT * FROM lado_skill_proposals
WHERE state = 'approved'
  AND filing_state IN ('filed', 'unconfirmed')
  AND plan_requested_at IS NULL
  AND plan_attempts < sqlc.arg(max_attempts)
ORDER BY created_at, rowid;

-- Only a proposal still in from_state and from_filing moves; zero rows means
-- it is in neither, or missing.
-- name: DecideLadoSkillProposal :execrows
UPDATE lado_skill_proposals
SET state = sqlc.arg(state),
    filing_state = sqlc.arg(filing_state),
    decided_at = sqlc.arg(decided_at),
    decided_by = sqlc.arg(decided_by),
    reject_reason = sqlc.arg(reject_reason)
WHERE id = sqlc.arg(id)
  AND state = sqlc.arg(from_state)
  AND filing_state = sqlc.arg(from_filing);

-- Only an approved proposal in from_filing moves; zero rows means it is not.
-- name: SetLadoSkillProposalFiling :execrows
UPDATE lado_skill_proposals
SET filing_state = sqlc.arg(filing_state),
    task_id = sqlc.arg(task_id),
    issue_ref = sqlc.arg(issue_ref)
WHERE id = sqlc.arg(id)
  AND state = 'approved'
  AND filing_state = sqlc.arg(from_filing);

-- name: SetLadoSkillProposalPlan :execrows
UPDATE lado_skill_proposals
SET plan_requested_at = sqlc.arg(plan_requested_at),
    plan_attempts = sqlc.arg(plan_attempts),
    plan_error = sqlc.arg(plan_error)
WHERE id = sqlc.arg(id);

-- An approval the daemon stopped in the middle of: whether its issue exists
-- is not known, so the developer retries or rejects it.
-- name: InterruptLadoSkillProposalFilings :execrows
UPDATE lado_skill_proposals
SET filing_state = 'interrupted'
WHERE state = 'approved' AND filing_state = 'filing';

-- name: InsertLadoSkillProposalRun :exec
INSERT INTO lado_skill_proposal_runs (
    id, project_id, run_trigger, state, reason, signals_sha256, truncated, groups_count,
    calls, proposed, started_at, finished_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- Only a running run finishes; zero rows means it is not running.
-- name: FinishLadoSkillProposalRun :execrows
UPDATE lado_skill_proposal_runs
SET state = sqlc.arg(state),
    reason = sqlc.arg(reason),
    signals_sha256 = sqlc.arg(signals_sha256),
    truncated = sqlc.arg(truncated),
    groups_count = sqlc.arg(groups_count),
    calls = sqlc.arg(calls),
    proposed = sqlc.arg(proposed),
    finished_at = sqlc.arg(finished_at)
WHERE id = sqlc.arg(id) AND state = 'running';

-- name: FailRunningLadoSkillProposalRuns :execrows
UPDATE lado_skill_proposal_runs
SET state = 'failed',
    reason = sqlc.arg(reason),
    finished_at = sqlc.arg(finished_at)
WHERE state = 'running';

-- name: ListLadoSkillProposalRuns :many
SELECT * FROM lado_skill_proposal_runs
WHERE project_id = ?
ORDER BY started_at DESC, rowid DESC
LIMIT sqlc.arg(row_limit);

-- The runs that called the agent, which count toward maxRunsPerDay.
-- name: CountLadoSkillProposalRunsSince :one
SELECT COUNT(*) FROM lado_skill_proposal_runs
WHERE project_id = sqlc.arg(project_id)
  AND calls > 0
  AND started_at >= sqlc.arg(since);

-- The project's last run that called the agent and judged its signals. A
-- failed or interrupted run judged nothing, so the next scheduled run tries
-- the same signals again.
-- name: GetLastJudgedLadoSkillProposalRun :one
SELECT * FROM lado_skill_proposal_runs
WHERE project_id = ?
  AND state IN ('done', 'nothing_to_do')
  AND calls > 0
ORDER BY finished_at DESC, rowid DESC
LIMIT 1;
