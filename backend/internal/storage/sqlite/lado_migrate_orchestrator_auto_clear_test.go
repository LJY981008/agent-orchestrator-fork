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

// The orchestrator auto clear migration (#186) adds three columns to
// lado_project_settings: the switch, on by default, the idle minutes, 60 by
// default within 5 to 1440, and the context tokens, 80,000 by default within
// 10,000 to 2,000,000. Existing rows take the defaults, and the down
// migration drops the columns.
func TestLadoMigrateOrchestratorAutoClear(t *testing.T) {
	ctx := context.Background()
	version := ladoMigrationVersion(t, "lado_orchestrator_auto_clear")
	db := openLadoDatabase(t, 1)
	if got := appliedVersion(t, db, ladoVersionTable); got != latestLadoMigration(t) || got < version {
		t.Fatalf("%s = %d, want the latest, at least %d", ladoVersionTable, got, version)
	}
	columns := []string{"orchestrator_auto_clear", "orchestrator_auto_clear_idle_minutes", "orchestrator_auto_clear_context_tokens"}
	// Later migrations add columns after these, so look for them in a row
	// rather than at the end.
	got := tableColumns(t, db, "lado_project_settings")
	if at := slices.Index(got, columns[0]); at < 0 || len(got) < at+len(columns) || !slices.Equal(got[at:at+len(columns)], columns) {
		t.Fatalf("lado_project_settings columns = %v, want them to have %v in a row", got, columns)
	}

	// A row from before the migration takes the defaults.
	provider := ladoMigrationProvider(t, db)
	if _, err := provider.DownTo(ctx, version-1); err != nil {
		t.Fatalf("down to %d: %v", version-1, err)
	}
	mustExec(t, db, `INSERT INTO lado_project_settings (project_id, lado_mode, updated_at) VALUES ('p', 1, CURRENT_TIMESTAMP)`)
	if _, err := provider.UpTo(ctx, version); err != nil {
		t.Fatalf("up to %d: %v", version, err)
	}
	read := func(project string) (int, int, int64) {
		t.Helper()
		var on, minutes int
		var tokens int64
		if err := db.QueryRow(`SELECT orchestrator_auto_clear, orchestrator_auto_clear_idle_minutes, orchestrator_auto_clear_context_tokens
			FROM lado_project_settings WHERE project_id = ?`, project).Scan(&on, &minutes, &tokens); err != nil {
			t.Fatalf("read %s: %v", project, err)
		}
		return on, minutes, tokens
	}
	if on, minutes, tokens := read("p"); on != 1 || minutes != 60 || tokens != 80000 {
		t.Fatalf("existing row = %d, %d, %d, want 1, 60, 80000", on, minutes, tokens)
	}
	mustExec(t, db, `INSERT INTO lado_project_settings (project_id, lado_mode, updated_at) VALUES ('q', 0, CURRENT_TIMESTAMP)`)
	if on, minutes, tokens := read("q"); on != 1 || minutes != 60 || tokens != 80000 {
		t.Fatalf("new row = %d, %d, %d, want 1, 60, 80000", on, minutes, tokens)
	}
	mustExec(t, db, `UPDATE lado_project_settings SET orchestrator_auto_clear = 0, orchestrator_auto_clear_idle_minutes = 5,
		orchestrator_auto_clear_context_tokens = 2000000 WHERE project_id = 'q'`)
	mustExec(t, db, `UPDATE lado_project_settings SET orchestrator_auto_clear_idle_minutes = 1440,
		orchestrator_auto_clear_context_tokens = 10000 WHERE project_id = 'q'`)
	for name, query := range map[string]string{
		"switch 2":          `UPDATE lado_project_settings SET orchestrator_auto_clear = 2`,
		"4 minutes":         `UPDATE lado_project_settings SET orchestrator_auto_clear_idle_minutes = 4`,
		"1441 minutes":      `UPDATE lado_project_settings SET orchestrator_auto_clear_idle_minutes = 1441`,
		"9999 tokens":       `UPDATE lado_project_settings SET orchestrator_auto_clear_context_tokens = 9999`,
		"2000001 tokens":    `UPDATE lado_project_settings SET orchestrator_auto_clear_context_tokens = 2000001`,
		"a null switch":     `UPDATE lado_project_settings SET orchestrator_auto_clear = NULL`,
		"null idle minutes": `UPDATE lado_project_settings SET orchestrator_auto_clear_idle_minutes = NULL`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}

	if _, err := provider.DownTo(ctx, version-1); err != nil {
		t.Fatalf("down to %d: %v", version-1, err)
	}
	for _, column := range columns {
		if slices.Contains(tableColumns(t, db, "lado_project_settings"), column) {
			t.Fatalf("lado_project_settings kept %s after the down migration", column)
		}
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if got, want := appliedVersion(t, db, ladoVersionTable), latestLadoMigration(t); got != want {
		t.Fatalf("%s after up again = %d, want %d", ladoVersionTable, got, want)
	}
}
