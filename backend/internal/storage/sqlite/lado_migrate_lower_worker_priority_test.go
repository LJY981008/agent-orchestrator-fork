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

// The lower worker priority migration (#248) adds lower_worker_priority to
// lado_dispatch_settings, on by default. A settings row from before it reads
// as on, the column takes only 0 and 1, and the down migration drops it.
func TestLadoMigrateLowerWorkerPriority(t *testing.T) {
	ctx := context.Background()
	version := ladoMigrationVersion(t, "lado_lower_worker_priority")
	db := openLadoDatabase(t, 1)
	if got := appliedVersion(t, db, ladoVersionTable); got != latestLadoMigration(t) || got < version {
		t.Fatalf("%s = %d, want the latest, at least %d", ladoVersionTable, got, version)
	}
	if !slices.Contains(tableColumns(t, db, "lado_dispatch_settings"), "lower_worker_priority") {
		t.Fatal("lado_dispatch_settings has no lower_worker_priority")
	}

	provider := ladoMigrationProvider(t, db)
	if _, err := provider.DownTo(ctx, version-1); err != nil {
		t.Fatalf("down to %d: %v", version-1, err)
	}
	if slices.Contains(tableColumns(t, db, "lado_dispatch_settings"), "lower_worker_priority") {
		t.Fatal("lado_dispatch_settings kept lower_worker_priority after the down migration")
	}
	mustExec(t, db, `INSERT INTO lado_dispatch_settings (id, max_concurrent, max_run_minutes, hold_on_memory_tight, updated_at)
		VALUES (1, 3, 480, 1, CURRENT_TIMESTAMP)`)
	if _, err := provider.UpTo(ctx, version); err != nil {
		t.Fatalf("up to %d: %v", version, err)
	}
	var on int
	if err := db.QueryRow(`SELECT lower_worker_priority FROM lado_dispatch_settings WHERE id = 1`).Scan(&on); err != nil {
		t.Fatalf("read the existing row: %v", err)
	}
	if on != 1 {
		t.Fatalf("existing row lower_worker_priority = %d, want 1", on)
	}
	mustExec(t, db, `UPDATE lado_dispatch_settings SET lower_worker_priority = 0`)
	for name, query := range map[string]string{
		"2":    `UPDATE lado_dispatch_settings SET lower_worker_priority = 2`,
		"null": `UPDATE lado_dispatch_settings SET lower_worker_priority = NULL`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("lower_worker_priority %s was accepted", name)
		}
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if got, want := appliedVersion(t, db, ladoVersionTable), latestLadoMigration(t); got != want {
		t.Fatalf("%s after up again = %d, want %d", ladoVersionTable, got, want)
	}
}
