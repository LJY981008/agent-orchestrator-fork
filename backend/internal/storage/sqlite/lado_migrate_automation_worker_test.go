//go:build !race

package sqlite

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// The test file keeps one top-level test: the sqlite-race CI shards split
// this package's tests by measured time, and every migration test opens a
// whole database (knowledge note sqlite-race-shard-shift).

// 0027 (#164) lets lado_automation_access take worker and keeps its rows,
// gives lado_automation_launches an access that reads read_only for the
// launches before it, and creates lado_automation_run_reports. Its down
// migration turns worker rows into read_only and drops what it added.
func TestLadoMigrate0027AutomationWorker(t *testing.T) {
	ctx := context.Background()
	db := openLadoDatabase(t, 1)
	if got, want := appliedVersion(t, db, ladoVersionTable), latestLadoMigration(t); got != want || got < 27 {
		t.Fatalf("%s = %d, want %d", ladoVersionTable, got, want)
	}
	provider := ladoMigrationProvider(t, db)
	if _, err := provider.DownTo(ctx, 26); err != nil {
		t.Fatalf("down to 0026: %v", err)
	}
	sha := "'" + strings.Repeat("b", 64) + "'"
	mustExec(t, db, `INSERT INTO lado_automation_access (automation_id, access, allowances, updated_at) VALUES
		('auto-ro', 'read_only', '[{"kind":"tool","value":"WebFetch"}]', '2026-12-14 00:00:00'),
		('auto-w', 'writes', '[]', '2026-12-14 01:00:00')`)
	mustExec(t, db, `INSERT INTO lado_automation_launches (session_id, automation_id, allowances_sha256, launched_at)
		VALUES ('s-old', 'auto-ro', `+sha+`, '2026-12-14 00:00:00')`)

	if _, err := provider.UpTo(ctx, 27); err != nil {
		t.Fatalf("up to 0027: %v", err)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_automation_access
		WHERE (automation_id = 'auto-ro' AND access = 'read_only' AND allowances = '[{"kind":"tool","value":"WebFetch"}]')
		   OR (automation_id = 'auto-w' AND access = 'writes' AND allowances = '[]')`); got != 2 {
		t.Fatalf("%d access rows kept as they were, want 2", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_automation_launches WHERE session_id = 's-old' AND access = 'read_only'`); got != 1 {
		t.Fatal("the launch before 0027 does not read read_only")
	}
	if got := tableColumns(t, db, "lado_automation_launches"); !slices.Equal(got,
		[]string{"session_id", "automation_id", "allowances_sha256", "launched_at", "access"}) {
		t.Fatalf("lado_automation_launches columns = %v", got)
	}
	wantReports := []string{"run_id", "automation_id", "session_id", "report_id", "state", "note", "reported_at", "settled_at"}
	if got := tableColumns(t, db, "lado_automation_run_reports"); !slices.Equal(got, wantReports) {
		t.Fatalf("lado_automation_run_reports columns = %v", got)
	}
	if got := ladoIndexColumns(t, db, "lado_automation_run_reports_automation"); !slices.Equal(got, []string{"automation_id", "settled_at"}) {
		t.Fatalf("run report index columns = %v", got)
	}
	for _, table := range []string{"lado_automation_access", "lado_automation_launches", "lado_automation_run_reports"} {
		if got := countRows(t, db, `SELECT COUNT(*) FROM pragma_foreign_key_list('`+table+`')`); got != 0 {
			t.Errorf("%s has %d foreign keys, want none", table, got)
		}
		if got := countRows(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND tbl_name = '`+table+`'`); got != 0 {
			t.Errorf("%s has %d triggers, want none", table, got)
		}
	}

	mustExec(t, db, `UPDATE lado_automation_access SET access = 'worker' WHERE automation_id = 'auto-ro'`)
	mustExec(t, db, `INSERT INTO lado_automation_access (automation_id, updated_at) VALUES ('auto-new', CURRENT_TIMESTAMP)`)
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_automation_access WHERE automation_id = 'auto-new' AND access = 'read_only' AND allowances = '[]'`); got != 1 {
		t.Error("the access defaults are not read_only and no allowances")
	}
	mustExec(t, db, `INSERT INTO lado_automation_launches (session_id, automation_id, access, allowances_sha256, launched_at)
		VALUES ('s-new', 'auto-ro', 'worker', `+sha+`, CURRENT_TIMESTAMP)`)
	mustExec(t, db, `INSERT INTO lado_automation_run_reports (run_id, automation_id, session_id, report_id, state, note, reported_at, settled_at)
		VALUES ('run-1', 'auto-ro', 's-new', 'rep-1', 'done', 'checked', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)
	runReport := func(run, state string) string {
		return `INSERT INTO lado_automation_run_reports (run_id, automation_id, session_id, report_id, state, note, reported_at, settled_at)
			VALUES ('` + run + `', 'a', 's', 'r', '` + state + `', '', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`
	}
	for name, query := range map[string]string{
		"another access":       `UPDATE lado_automation_access SET access = 'none'`,
		"a writes launch":      `UPDATE lado_automation_launches SET access = 'writes'`,
		"a NULL launch access": `UPDATE lado_automation_launches SET access = NULL`,
		"a second run report":  runReport("run-1", "done"),
		"a checkpoint report":  runReport("run-2", "checkpoint"),
		"an empty run":         runReport("", "done"),
		"an empty report":      `UPDATE lado_automation_run_reports SET report_id = ''`,
		"no settle time":       `UPDATE lado_automation_run_reports SET settled_at = NULL`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	for _, state := range []string{"stuck", "needs_input"} {
		mustExec(t, db, runReport("run-"+state, state))
	}

	if _, err := provider.DownTo(ctx, 26); err != nil {
		t.Fatalf("down from 0027: %v", err)
	}
	if tableExists(t, db, "lado_automation_run_reports") {
		t.Error("lado_automation_run_reports is still there after the down migration")
	}
	if got := tableColumns(t, db, "lado_automation_launches"); !slices.Equal(got,
		[]string{"session_id", "automation_id", "allowances_sha256", "launched_at"}) {
		t.Errorf("lado_automation_launches columns after down = %v", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_automation_launches`); got != 2 {
		t.Errorf("%d launches after down, want 2", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_automation_access WHERE automation_id = 'auto-ro' AND access = 'read_only'`); got != 1 {
		t.Error("the worker row did not turn read_only")
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_automation_access`); got != 3 {
		t.Errorf("%d access rows after down, want 3", got)
	}
	if _, err := db.Exec(`UPDATE lado_automation_access SET access = 'worker'`); err == nil {
		t.Error("worker was accepted after the down migration")
	}
	if _, err := provider.UpTo(ctx, 27); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
