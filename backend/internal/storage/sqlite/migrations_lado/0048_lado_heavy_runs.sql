-- LADO fork: cap the CPU cores one LADO worker uses and how many heavy builds
-- and tests run at once on the computer (issue #257,
-- domain.LadoDispatchSettings.WorkerCPULimit and MaxHeavyRuns). -1 lets LADO
-- pick from the core count, 0 turns it off; a stored settings row reads as
-- automatic.

-- +goose Up
ALTER TABLE lado_dispatch_settings ADD COLUMN worker_cpu_limit INTEGER NOT NULL DEFAULT -1 CHECK (worker_cpu_limit BETWEEN -1 AND 64);
ALTER TABLE lado_dispatch_settings ADD COLUMN max_heavy_runs INTEGER NOT NULL DEFAULT -1 CHECK (max_heavy_runs BETWEEN -1 AND 8);

-- +goose Down
ALTER TABLE lado_dispatch_settings DROP COLUMN max_heavy_runs;
ALTER TABLE lado_dispatch_settings DROP COLUMN worker_cpu_limit;
