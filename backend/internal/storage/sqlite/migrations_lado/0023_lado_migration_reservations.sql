-- LADO fork: migration numbers LADO sets aside for tasks (issue #128,
-- domain.LadoMigrationReservation).
--
-- One row is one number on one sequential track of one repository (repo is
-- empty for a single-repository project, the child repository's folder in a
-- workspace). A row is open while released_at is NULL; releasing it records
-- why. Two partial unique indexes keep the open rows apart: no two open
-- reservations of a project share a number on a track, and a task holds at
-- most one open reservation per repository and track. A merged task's
-- reservation stays open, so its number is never handed out again before the
-- base is fetched. No change trigger and no FOREIGN KEY, as in 0022: the
-- screen shows no reservations, and the store releases a cancelled task's
-- rows itself.

-- +goose Up
CREATE TABLE lado_migration_reservations (
    id              TEXT PRIMARY KEY NOT NULL,
    project_id      TEXT NOT NULL CHECK (project_id <> ''),
    task_id         TEXT NOT NULL CHECK (task_id <> ''),
    repo            TEXT NOT NULL DEFAULT '',
    track           TEXT NOT NULL CHECK (track <> ''),
    number          INTEGER NOT NULL CHECK (number > 0),
    width           INTEGER NOT NULL CHECK (width > 0),
    reserved_at     TIMESTAMP NOT NULL,
    released_at     TIMESTAMP,
    released_reason TEXT NOT NULL DEFAULT '' CHECK (released_reason IN
        ('', 'cancelled', 'superseded', 'renumbered')),
    CHECK ((released_at IS NULL) = (released_reason = ''))
);

CREATE UNIQUE INDEX lado_migration_reservations_open_number
    ON lado_migration_reservations (project_id, repo, track, number)
    WHERE released_at IS NULL;

CREATE UNIQUE INDEX lado_migration_reservations_open_task
    ON lado_migration_reservations (task_id, repo, track)
    WHERE released_at IS NULL;

-- +goose Down
DROP INDEX lado_migration_reservations_open_task;
DROP INDEX lado_migration_reservations_open_number;
DROP TABLE lado_migration_reservations;
