-- LADO fork: migration numbers LADO sets aside for tasks (issue #128).

-- name: InsertLadoMigrationReservation :one
INSERT INTO lado_migration_reservations (
    id, project_id, task_id, repo, track, number, width, reserved_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id, project_id, task_id, repo, track, number, width,
    reserved_at, released_at, released_reason;

-- name: ListOpenLadoMigrationReservationsForTask :many
SELECT id, project_id, task_id, repo, track, number, width,
    reserved_at, released_at, released_reason
FROM lado_migration_reservations
WHERE task_id = ? AND released_at IS NULL
ORDER BY repo, track, number;

-- name: ListOpenLadoMigrationReservationsForProject :many
SELECT id, project_id, task_id, repo, track, number, width,
    reserved_at, released_at, released_reason
FROM lado_migration_reservations
WHERE project_id = ? AND released_at IS NULL
ORDER BY repo, track, number;

-- name: MaxOpenLadoMigrationNumber :one
-- The largest open number of a project's track; 0 when it has none.
SELECT CAST(COALESCE(MAX(number), 0) AS INTEGER) AS max_number
FROM lado_migration_reservations
WHERE project_id = ? AND repo = ? AND track = ? AND released_at IS NULL;

-- name: ReleaseLadoMigrationReservation :execrows
UPDATE lado_migration_reservations
SET released_at = ?,
    released_reason = ?
WHERE id = ? AND released_at IS NULL;

-- name: ReleaseOpenLadoMigrationReservationsForTask :execrows
UPDATE lado_migration_reservations
SET released_at = ?,
    released_reason = ?
WHERE task_id = ? AND released_at IS NULL;
