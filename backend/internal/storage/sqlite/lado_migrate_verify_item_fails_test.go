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

// The verify item fails migration (#126) creates lado_verify_item_fails with
// one foreign key to lado_executions, its checks, a unique index over the
// open rows only and no change trigger, and adds lado_audit_events_by_subject.
// Its down migration drops the table and the audit index and keeps the audit
// events; going up again brings the table back empty.
func TestLadoMigrateVerifyItemFails(t *testing.T) {
	ctx := context.Background()
	version := ladoMigrationVersion(t, "lado_verify_item_fails")
	db := openLadoDatabase(t, 1)
	if got := appliedVersion(t, db, ladoVersionTable); got < version {
		t.Fatalf("%s = %d, want at least %d", ladoVersionTable, got, version)
	}
	if got := tableColumns(t, db, "lado_verify_item_fails"); !slices.Equal(got, []string{
		"id", "execution_session_id", "pr_url", "head_sha", "kind", "code", "failed_at", "cleared_at", "cleared_outcome",
	}) {
		t.Fatalf("lado_verify_item_fails columns = %v", got)
	}
	for index, want := range map[string][]string{
		"lado_verify_item_fails_open":         {"execution_session_id", "head_sha", "kind"},
		"lado_verify_item_fails_by_execution": {"execution_session_id", "failed_at"},
		"lado_audit_events_by_subject":        {"subject_kind", "subject_id", "action"},
	} {
		if got := ladoIndexColumns(t, db, index); !slices.Equal(got, want) {
			t.Errorf("%s columns = %v, want %v", index, got, want)
		}
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM pragma_index_list('lado_verify_item_fails')
		WHERE name = 'lado_verify_item_fails_open' AND "unique" = 1 AND partial = 1`); got != 1 {
		t.Error("lado_verify_item_fails_open is not a partial unique index")
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM pragma_foreign_key_list('lado_verify_item_fails')
		WHERE "table" = 'lado_executions' AND "from" = 'execution_session_id'`); got != 1 {
		t.Error("lado_verify_item_fails does not refer to lado_executions")
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND tbl_name = 'lado_verify_item_fails'`); got != 0 {
		t.Errorf("lado_verify_item_fails has %d triggers, want none", got)
	}

	insertLadoExecutionFixture(t, db)
	insert := func(id, head, kind, cleared, outcome string) string {
		return `INSERT INTO lado_verify_item_fails (id, execution_session_id, pr_url, head_sha, kind, code, failed_at, cleared_at, cleared_outcome)
			VALUES ('` + id + `', 'session', 'https://github.com/o/r/pull/1', '` + head + `', '` + kind + `', 'command_failed',
			CURRENT_TIMESTAMP, ` + cleared + `, '` + outcome + `')`
	}
	mustExec(t, db, insert("f-1", "h1", "commands", "NULL", ""))
	mustExec(t, db, insert("f-2", "h1", "required_checks", "NULL", ""))
	mustExec(t, db, insert("f-3", "h2", "commands", "NULL", ""))
	// Cleared rows of the same head and kind sit beside the open one.
	mustExec(t, db, insert("f-4", "h1", "commands", "CURRENT_TIMESTAMP", "pass"))
	mustExec(t, db, insert("f-5", "h1", "commands", "CURRENT_TIMESTAMP", "confirm"))
	mustExec(t, db, insert("f-6", "h1", "commands", "CURRENT_TIMESTAMP", "info"))
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_verify_item_fails
		WHERE id = 'f-1' AND cleared_at IS NULL AND cleared_outcome = ''`); got != 1 {
		t.Error("an open row is not without a clearing")
	}
	for name, query := range map[string]string{
		"a second open row":          insert("f-7", "h1", "commands", "NULL", ""),
		"a second id":                insert("f-1", "h3", "commands", "NULL", ""),
		"a fail of no execution":     `INSERT INTO lado_verify_item_fails (id, execution_session_id, head_sha, kind, failed_at) VALUES ('fx', 'missing', 'h', 'commands', CURRENT_TIMESTAMP)`,
		"an empty id":                insert("", "h3", "commands", "NULL", ""),
		"an empty head":              insert("f-8", "", "commands", "NULL", ""),
		"an empty kind":              insert("f-9", "h3", "", "NULL", ""),
		"a clearing by fail":         insert("f-10", "h3", "commands", "CURRENT_TIMESTAMP", "fail"),
		"a clearing by wait":         insert("f-11", "h3", "commands", "CURRENT_TIMESTAMP", "wait"),
		"a clearing without outcome": insert("f-12", "h3", "commands", "CURRENT_TIMESTAMP", ""),
		"an outcome without time":    insert("f-13", "h3", "commands", "NULL", "pass"),
		"no fail time":               `UPDATE lado_verify_item_fails SET failed_at = NULL WHERE id = 'f-1'`,
		"reopening beside an open":   `UPDATE lado_verify_item_fails SET cleared_at = NULL, cleared_outcome = '' WHERE id = 'f-4'`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	// Clearing the open row lets a new fail of the same head and kind open.
	mustExec(t, db, `UPDATE lado_verify_item_fails SET cleared_at = CURRENT_TIMESTAMP, cleared_outcome = 'pass' WHERE id = 'f-1'`)
	mustExec(t, db, insert("f-7", "h1", "commands", "NULL", ""))

	mustExec(t, db, `INSERT INTO lado_audit_events (at, actor, action, subject_kind, subject_id, payload_json, prev_sha256)
		VALUES (CURRENT_TIMESTAMP, 'human', 'integration.approved', 'execution', 'session', '{}', ?)`, strings.Repeat("0", 64))
	provider := ladoMigrationProvider(t, db)
	if _, err := provider.DownTo(ctx, version-1); err != nil {
		t.Fatalf("down to %d: %v", version-1, err)
	}
	if tableExists(t, db, "lado_verify_item_fails") {
		t.Fatal("lado_verify_item_fails survived the down migration")
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'lado_audit_events_by_subject'`); got != 0 {
		t.Fatal("lado_audit_events_by_subject survived the down migration")
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_audit_events WHERE action = 'integration.approved'`); got != 1 {
		t.Fatalf("audit events after the down migration = %d, want 1", got)
	}
	if !tableExists(t, db, "lado_verifications") {
		t.Fatal("the down migration dropped lado_verifications")
	}
	if _, err := provider.UpTo(ctx, version); err != nil {
		t.Fatalf("up to %d again: %v", version, err)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_verify_item_fails`); got != 0 {
		t.Errorf("lado_verify_item_fails has %d rows after going up again, want none", got)
	}
	if got := ladoIndexColumns(t, db, "lado_audit_events_by_subject"); !slices.Equal(got, []string{"subject_kind", "subject_id", "action"}) {
		t.Errorf("lado_audit_events_by_subject columns after going up again = %v", got)
	}
	mustExec(t, db, insert("f-1", "h1", "commands", "NULL", ""))
}
