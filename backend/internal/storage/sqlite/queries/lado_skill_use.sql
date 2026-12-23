-- LADO fork: whether LADO workers read the skills their plan named, and the
-- skill notes they report (issue #236, migrations_lado/0043).

-- name: ListLadoSkillScans :many
SELECT * FROM lado_skill_scans
WHERE session_id = sqlc.arg(session_id)
ORDER BY source_path;

-- name: UpsertLadoSkillScan :exec
INSERT INTO lado_skill_scans (session_id, source_path, state_json, problem, scanned_at)
VALUES (sqlc.arg(session_id), sqlc.arg(source_path), sqlc.arg(state_json), sqlc.arg(problem), sqlc.arg(scanned_at))
ON CONFLICT (session_id, source_path) DO UPDATE SET
    state_json = excluded.state_json,
    problem = excluded.problem,
    scanned_at = excluded.scanned_at;

-- name: UpsertLadoSkillRead :exec
-- Saves a skill's read record. The first read seen stays: its time, file and
-- way are kept once set, and an ambiguous command stays seen.
INSERT INTO lado_skill_reads (session_id, skill, listed, skill_path, how, ambiguous, read_at)
VALUES (
    sqlc.arg(session_id), sqlc.arg(skill), sqlc.arg(listed), sqlc.arg(skill_path),
    sqlc.arg(how), sqlc.arg(ambiguous), sqlc.narg(read_at)
)
ON CONFLICT (session_id, skill) DO UPDATE SET
    listed = excluded.listed,
    skill_path = CASE WHEN lado_skill_reads.read_at IS NULL THEN excluded.skill_path ELSE lado_skill_reads.skill_path END,
    how = CASE WHEN lado_skill_reads.read_at IS NULL THEN excluded.how ELSE lado_skill_reads.how END,
    ambiguous = MAX(lado_skill_reads.ambiguous, excluded.ambiguous),
    read_at = COALESCE(lado_skill_reads.read_at, excluded.read_at);

-- name: ListLadoSkillReads :many
SELECT * FROM lado_skill_reads
WHERE session_id = sqlc.arg(session_id)
ORDER BY skill;

-- name: DeleteWaitingLadoSkillNotes :exec
DELETE FROM lado_skill_notes
WHERE session_id = sqlc.arg(session_id) AND state = 'waiting';

-- name: InsertLadoSkillNote :execrows
-- Adds a waiting note; a note the session already has (in any state) stays
-- as it is.
INSERT INTO lado_skill_notes (
    project_id, task_id, session_id, kind, repo, skill, wrong, right_text, state, assigned_task_id, created_at, updated_at
)
VALUES (
    sqlc.arg(project_id), sqlc.arg(task_id), sqlc.arg(session_id), sqlc.arg(kind), sqlc.arg(repo), sqlc.arg(skill),
    sqlc.arg(wrong), sqlc.arg(right_text), 'waiting', '', sqlc.arg(created_at), sqlc.arg(created_at)
)
ON CONFLICT (session_id, kind, repo, skill, wrong) DO NOTHING;

-- name: ListLadoSkillNotesByProject :many
-- A project's update and candidate notes that are not finished: waiting,
-- open or assigned.
SELECT * FROM lado_skill_notes
WHERE project_id = sqlc.arg(project_id)
  AND kind <> 'extra'
  AND state IN ('waiting', 'open', 'assigned')
ORDER BY created_at, id;

-- name: ListLadoSkillNotesBySession :many
SELECT * FROM lado_skill_notes
WHERE session_id = sqlc.arg(session_id)
ORDER BY created_at, id;

-- name: MoveLadoSkillNote :execrows
-- Moves a note from the state the caller read to another; a null
-- assigned_task_id keeps the one it has.
UPDATE lado_skill_notes
SET state = sqlc.arg(to_state),
    assigned_task_id = COALESCE(sqlc.narg(assigned_task_id), assigned_task_id),
    updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id) AND state = sqlc.arg(from_state);
