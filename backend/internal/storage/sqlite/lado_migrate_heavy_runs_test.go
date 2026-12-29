//go:build !race

package sqlite

import (
	"context"
	"slices"
	"testing"
)

// The test file keeps one top-level test: the sqlite-race CI shards split
// this package's tests by measured time, and every migration test opens a
// whole database (knowledge note sqlite-race-shard-shift).

// The heavy runs migration (#257) adds worker_cpu_limit and max_heavy_runs
// to lado_dispatch_settings, both -1 (automatic) by default. A settings row
// from before it reads as automatic, the columns take -1, 0 and their ranges
// only, and the down migration drops them.
func TestLadoMigrateHeavyRuns(t *testing.T) {
	ctx := context.Background()
	version := ladoMigrationVersion(t, "lado_heavy_runs")
	db := openLadoDatabase(t, 1)
	if got := appliedVersion(t, db, ladoVersionTable); got != latestLadoMigration(t) || got < version {
		t.Fatalf("%s = %d, want the latest, at least %d", ladoVersionTable, got, version)
	}
	columns := []string{"worker_cpu_limit", "max_heavy_runs"}
	for _, column := range columns {
		if !slices.Contains(tableColumns(t, db, "lado_dispatch_settings"), column) {
			t.Fatalf("lado_dispatch_settings has no %s", column)
		}
	}

	provider := ladoMigrationProvider(t, db)
	if _, err := provider.DownTo(ctx, version-1); err != nil {
		t.Fatalf("down to %d: %v", version-1, err)
	}
	for _, column := range columns {
		if slices.Contains(tableColumns(t, db, "lado_dispatch_settings"), column) {
			t.Fatalf("lado_dispatch_settings kept %s after the down migration", column)
		}
	}
	mustExec(t, db, `INSERT INTO lado_dispatch_settings (id, max_concurrent, max_run_minutes, hold_on_memory_tight, updated_at)
		VALUES (1, 3, 480, 1, CURRENT_TIMESTAMP)`)
	if _, err := provider.UpTo(ctx, version); err != nil {
		t.Fatalf("up to %d: %v", version, err)
	}
	var limit, runs int
	if err := db.QueryRow(`SELECT worker_cpu_limit, max_heavy_runs FROM lado_dispatch_settings WHERE id = 1`).Scan(&limit, &runs); err != nil {
		t.Fatalf("read the existing row: %v", err)
	}
	if limit != -1 || runs != -1 {
		t.Fatalf("existing row worker_cpu_limit = %d, max_heavy_runs = %d, want -1 and -1", limit, runs)
	}
	for _, query := range []string{
		`UPDATE lado_dispatch_settings SET worker_cpu_limit = 0, max_heavy_runs = 0`,
		`UPDATE lado_dispatch_settings SET worker_cpu_limit = 64, max_heavy_runs = 8`,
		`UPDATE lado_dispatch_settings SET worker_cpu_limit = 1, max_heavy_runs = 1`,
	} {
		mustExec(t, db, query)
	}
	for name, query := range map[string]string{
		"cpu 65":    `UPDATE lado_dispatch_settings SET worker_cpu_limit = 65`,
		"cpu -2":    `UPDATE lado_dispatch_settings SET worker_cpu_limit = -2`,
		"cpu null":  `UPDATE lado_dispatch_settings SET worker_cpu_limit = NULL`,
		"runs 9":    `UPDATE lado_dispatch_settings SET max_heavy_runs = 9`,
		"runs -2":   `UPDATE lado_dispatch_settings SET max_heavy_runs = -2`,
		"runs null": `UPDATE lado_dispatch_settings SET max_heavy_runs = NULL`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if got, want := appliedVersion(t, db, ladoVersionTable), latestLadoMigration(t); got != want {
		t.Fatalf("%s after up again = %d, want %d", ladoVersionTable, got, want)
	}
}
