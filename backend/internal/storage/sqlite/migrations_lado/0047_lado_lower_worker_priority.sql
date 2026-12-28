-- LADO fork: start LADO's workers at a lower CPU priority (issue #248,
-- domain.LadoDispatchSettings.LowerWorkerPriority). On by default, so a
-- stored settings row reads as on.

-- +goose Up
ALTER TABLE lado_dispatch_settings ADD COLUMN lower_worker_priority INTEGER NOT NULL DEFAULT 1 CHECK (lower_worker_priority IN (0, 1));

-- +goose Down
ALTER TABLE lado_dispatch_settings DROP COLUMN lower_worker_priority;
