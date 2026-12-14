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

// ladoAutomationAccessTables are 0026's tables with their columns in order.
var ladoAutomationAccessTables = []struct {
	name    string
	columns []string
}{
	{"lado_automation_access", []string{"automation_id", "access", "allowances", "updated_at"}},
	{"lado_automation_launches", []string{"session_id", "automation_id", "allowances_sha256", "launched_at"}},
}

// 0026 creates the automation access and launch tables with their defaults
// and checks, without a trigger or a foreign key. The database is taken back
// to 0026, so the later migrations that change these tables (0027, #164) do
// not show.
func TestLadoMigrate0026AutomationAccessTables(t *testing.T) {
	db := openLadoDatabase(t, 2)
	if got, want := appliedVersion(t, db, ladoVersionTable), latestLadoMigration(t); got != want || got < 26 {
		t.Fatalf("%s = %d, want %d", ladoVersionTable, got, want)
	}
	if _, err := ladoMigrationProvider(t, db).DownTo(context.Background(), 26); err != nil {
		t.Fatalf("down to 0026: %v", err)
	}
	if got := appliedVersion(t, db, ladoVersionTable); got != 26 {
		t.Fatalf("%s after down to 0026 = %d, want 26", ladoVersionTable, got)
	}
	for _, table := range ladoAutomationAccessTables {
		if got := tableColumns(t, db, table.name); !slices.Equal(got, table.columns) {
			t.Errorf("%s columns = %v, want %v", table.name, got, table.columns)
		}
		if got := countRows(t, db, `SELECT COUNT(*) FROM pragma_foreign_key_list('`+table.name+`')`); got != 0 {
			t.Errorf("%s has %d foreign keys, want none", table.name, got)
		}
		if got := countRows(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND tbl_name = '`+table.name+`'`); got != 0 {
			t.Errorf("%s has %d triggers, want none", table.name, got)
		}
		if got := countRows(t, db, `SELECT COUNT(*) FROM `+table.name); got != 0 {
			t.Errorf("%s has %d rows after the migration, want none", table.name, got)
		}
	}

	mustExec(t, db, `INSERT INTO lado_automation_access (automation_id, updated_at) VALUES ('a', CURRENT_TIMESTAMP)`)
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_automation_access WHERE access = 'read_only' AND allowances = '[]'`); got != 1 {
		t.Error("the defaults are not read_only and no allowances")
	}
	mustExec(t, db, `UPDATE lado_automation_access SET access = 'writes', allowances = '[{"kind":"tool","value":"WebFetch"}]'`)
	sha := "'" + strings.Repeat("a", 64) + "'"
	mustExec(t, db, `INSERT INTO lado_automation_launches (session_id, automation_id, allowances_sha256, launched_at)
		VALUES ('s', 'a', `+sha+`, CURRENT_TIMESTAMP)`)
	for name, query := range map[string]string{
		"a second access row":   `INSERT INTO lado_automation_access (automation_id, updated_at) VALUES ('a', CURRENT_TIMESTAMP)`,
		"an empty automation":   `INSERT INTO lado_automation_access (automation_id, updated_at) VALUES ('', CURRENT_TIMESTAMP)`,
		"another access":        `UPDATE lado_automation_access SET access = 'none'`,
		"allowances not JSON":   `UPDATE lado_automation_access SET allowances = 'x'`,
		"allowances an object":  `UPDATE lado_automation_access SET allowances = '{}'`,
		"no access time":        `UPDATE lado_automation_access SET updated_at = NULL`,
		"a second launch":       `INSERT INTO lado_automation_launches (session_id, automation_id, allowances_sha256, launched_at) VALUES ('s', 'b', ` + sha + `, CURRENT_TIMESTAMP)`,
		"an empty session":      `INSERT INTO lado_automation_launches (session_id, automation_id, allowances_sha256, launched_at) VALUES ('', 'a', ` + sha + `, CURRENT_TIMESTAMP)`,
		"a launch without auto": `UPDATE lado_automation_launches SET automation_id = ''`,
		"a short sha":           `UPDATE lado_automation_launches SET allowances_sha256 = 'abc'`,
		"no launch time":        `UPDATE lado_automation_launches SET launched_at = NULL`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
