-- LADO fork: repository harness splits (issue #119). Every state change is
-- a compare-and-set on the state it starts from.

-- name: InsertLadoSetupRepoSplit :exec
INSERT INTO lado_setup_repo_splits (
    id, project_id, state, base_ref, base_commit, plan_sha256, proof_nonce, os, actor, created_at, updated_at
) VALUES (?, ?, 'pending_merge', ?, ?, ?, ?, ?, ?, ?, ?);

-- name: InsertLadoSetupRepoSplitEntry :exec
INSERT INTO lado_setup_repo_split_entries (
    split_id, position, target, tool, kind, name, repo_path, repo_key, original_sha256,
    content_kind, content_sha256, size_bytes, executable, instruction_target, connector_key
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetLadoSetupRepoSplit :one
SELECT id, project_id, state, abandon_reason, task_id, revert_task_id, base_ref, base_commit,
    plan_sha256, proof_nonce, os, actor, error, created_at, activated_at, revert_requested_at,
    ended_at, updated_at
FROM lado_setup_repo_splits
WHERE id = ?;

-- name: ListLadoSetupRepoSplitsForProject :many
-- A project's splits, newest first.
SELECT id, project_id, state, abandon_reason, task_id, revert_task_id, base_ref, base_commit,
    plan_sha256, proof_nonce, os, actor, error, created_at, activated_at, revert_requested_at,
    ended_at, updated_at
FROM lado_setup_repo_splits
WHERE project_id = ?
ORDER BY created_at DESC, id DESC;

-- name: ListOpenLadoSetupRepoSplits :many
-- The splits that wait for their cleanup or revert task, oldest first.
SELECT id, project_id, state, abandon_reason, task_id, revert_task_id, base_ref, base_commit,
    plan_sha256, proof_nonce, os, actor, error, created_at, activated_at, revert_requested_at,
    ended_at, updated_at
FROM lado_setup_repo_splits
WHERE state IN ('pending_merge', 'reverting')
ORDER BY created_at, id;

-- name: ListLadoSetupRepoSplitEntries :many
SELECT split_id, position, target, tool, kind, name, repo_path, repo_key, original_sha256,
    content_kind, content_sha256, size_bytes, executable, instruction_target, connector_key,
    entry_state, skip_reason, item_id, connector_id, rules_before_sha256, rules_after_sha256
FROM lado_setup_repo_split_entries
WHERE split_id = ?
ORDER BY position;

-- name: SetLadoSetupRepoSplitTask :execrows
-- The cleanup task is recorded once, while the split waits for it.
UPDATE lado_setup_repo_splits
SET task_id = ?, updated_at = ?
WHERE id = ? AND state = 'pending_merge' AND task_id = '';

-- name: SetLadoSetupRepoSplitRevertTask :execrows
-- The revert task is recorded once per revert.
UPDATE lado_setup_repo_splits
SET revert_task_id = ?, updated_at = ?
WHERE id = ? AND state = 'reverting' AND revert_task_id = '';

-- name: SetLadoSetupRepoSplitError :execrows
-- Only a changed error is written, so a loop that fails the same way every
-- minute publishes nothing new.
UPDATE lado_setup_repo_splits
SET error = sqlc.arg(error), updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id) AND error <> sqlc.arg(error);

-- name: SetLadoSetupRepoSplitEntryConnector :execrows
UPDATE lado_setup_repo_split_entries
SET connector_id = ?
WHERE split_id = ? AND position = ? AND target = 'connector' AND entry_state = 'pending';

-- name: SkipLadoSetupRepoSplitEntry :execrows
UPDATE lado_setup_repo_split_entries
SET entry_state = 'skipped', skip_reason = ?
WHERE split_id = ? AND position = ? AND target = 'connector' AND entry_state = 'pending';

-- name: ActivateLadoSetupRepoSplit :execrows
UPDATE lado_setup_repo_splits
SET state = 'active', activated_at = ?, error = '', updated_at = ?
WHERE id = ? AND state = 'pending_merge';

-- name: ActivateLadoSetupRepoSplitEntry :execrows
-- A connector entry is activated only once its connector id is recorded.
UPDATE lado_setup_repo_split_entries
SET entry_state = 'active', item_id = ?, rules_before_sha256 = ?, rules_after_sha256 = ?
WHERE split_id = ? AND position = ? AND entry_state = 'pending'
  AND (target <> 'connector' OR connector_id <> '');

-- name: AbandonLadoSetupRepoSplit :execrows
UPDATE lado_setup_repo_splits
SET state = 'abandoned', abandon_reason = ?, ended_at = ?, updated_at = ?
WHERE id = ? AND state = 'pending_merge';

-- name: AbandonTasklessLadoSetupRepoSplit :execrows
-- A split abandoned as missing its task, or discarded, has none.
UPDATE lado_setup_repo_splits
SET state = 'abandoned', abandon_reason = ?, ended_at = ?, updated_at = ?
WHERE id = ? AND state = 'pending_merge' AND task_id = '';

-- name: BeginLadoSetupRepoSplitRevert :execrows
UPDATE lado_setup_repo_splits
SET state = 'reverting', revert_requested_at = ?, revert_task_id = '', error = '', updated_at = ?
WHERE id = ? AND state = 'active';

-- name: CancelLadoSetupRepoSplitRevert :execrows
UPDATE lado_setup_repo_splits
SET state = 'active', error = '', updated_at = ?
WHERE id = ? AND state = 'reverting';

-- name: CompleteLadoSetupRepoSplitRevert :execrows
UPDATE lado_setup_repo_splits
SET state = 'reverted', ended_at = ?, error = '', updated_at = ?
WHERE id = ? AND state = 'reverting';

-- name: RevertLadoSetupRepoSplitEntries :execrows
UPDATE lado_setup_repo_split_entries
SET entry_state = 'reverted'
WHERE split_id = ? AND entry_state = 'active';

-- name: SoftDeleteLadoSetupItemsOfRepoSplit :execrows
-- The live items a split's entries created end with its revert. Their
-- versions stay.
UPDATE lado_setup_items
SET deleted_at = ?
WHERE lado_setup_items.deleted_at IS NULL AND lado_setup_items.restored_at IS NULL
  AND lado_setup_items.id IN (
    SELECT lado_setup_repo_split_entries.item_id FROM lado_setup_repo_split_entries
    WHERE lado_setup_repo_split_entries.split_id = ? AND lado_setup_repo_split_entries.item_id IS NOT NULL
  );
