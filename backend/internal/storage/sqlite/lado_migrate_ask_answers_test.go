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

// 0028 (#129) creates lado_ask_answers with its checks and two indexes,
// without a foreign key or trigger. Its down migration drops only that table
// and keeps 0027's rows; going up again brings it back empty.
func TestLadoMigrate0028AskAnswers(t *testing.T) {
	ctx := context.Background()
	db := openLadoDatabase(t, 1)
	if got, want := appliedVersion(t, db, ladoVersionTable), latestLadoMigration(t); got != want || got < 28 {
		t.Fatalf("%s = %d, want %d", ladoVersionTable, got, want)
	}
	wantColumns := []string{"id", "project_id", "session_id", "ask_key", "kind", "outcome", "task_id", "issue",
		"question", "answer", "created_at"}
	if got := tableColumns(t, db, "lado_ask_answers"); !slices.Equal(got, wantColumns) {
		t.Fatalf("lado_ask_answers columns = %v", got)
	}
	if got := ladoIndexColumns(t, db, "lado_ask_answers_project"); !slices.Equal(got, []string{"project_id", "created_at"}) {
		t.Errorf("project index columns = %v", got)
	}
	if got := ladoIndexColumns(t, db, "lado_ask_answers_session"); !slices.Equal(got, []string{"session_id", "ask_key", "created_at"}) {
		t.Errorf("session index columns = %v", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM pragma_foreign_key_list('lado_ask_answers')`); got != 0 {
		t.Errorf("lado_ask_answers has %d foreign keys, want none", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND tbl_name = 'lado_ask_answers'`); got != 0 {
		t.Errorf("lado_ask_answers has %d triggers, want none", got)
	}

	insert := func(id, kind, outcome, answer string) string {
		return `INSERT INTO lado_ask_answers (id, project_id, session_id, ask_key, kind, outcome, answer, created_at)
			VALUES ('` + id + `', 'p', 's', 'ni:0123456789abcdef', '` + kind + `', '` + outcome + `', '` + answer + `', CURRENT_TIMESTAMP)`
	}
	mustExec(t, db, insert("a-1", "needs_input", "answered", "main"))
	mustExec(t, db, insert("a-2", "chat_approval", "answered", "allow"))
	mustExec(t, db, insert("a-3", "chat_input", "resolved", ""))
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_ask_answers
		WHERE id = 'a-3' AND task_id = '' AND issue = 0 AND question = '' AND answer = ''`); got != 1 {
		t.Error("the defaults are not an empty task, issue 0 and empty texts")
	}
	for name, query := range map[string]string{
		"a second id":       insert("a-1", "needs_input", "answered", "x"),
		"another outcome":   insert("a-4", "needs_input", "dismissed", ""),
		"another kind":      insert("a-5", "verify_confirm", "answered", "x"),
		"a resolved answer": insert("a-6", "needs_input", "resolved", "x"),
		"an empty id":       insert("", "needs_input", "answered", "x"),
		"an empty key":      `UPDATE lado_ask_answers SET ask_key = '' WHERE id = 'a-1'`,
		"a negative issue":  `UPDATE lado_ask_answers SET issue = -1 WHERE id = 'a-1'`,
		"no time":           `UPDATE lado_ask_answers SET created_at = NULL WHERE id = 'a-1'`,
		"a NULL outcome":    `UPDATE lado_ask_answers SET outcome = NULL WHERE id = 'a-1'`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}

	mustExec(t, db, `INSERT INTO lado_automation_run_reports (run_id, automation_id, session_id, report_id, state, note, reported_at, settled_at)
		VALUES ('run-1', 'auto', 's', 'rep', 'done', 'ok', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)
	provider := ladoMigrationProvider(t, db)
	if _, err := provider.DownTo(ctx, 27); err != nil {
		t.Fatalf("down to 0027: %v", err)
	}
	if got := appliedVersion(t, db, ladoVersionTable); got != 27 {
		t.Fatalf("%s after the down migration = %d, want 27", ladoVersionTable, got)
	}
	if tableExists(t, db, "lado_ask_answers") {
		t.Fatal("lado_ask_answers survived the 0028 down migration")
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_automation_run_reports WHERE run_id = 'run-1'`); got != 1 {
		t.Fatalf("0027 rows after the down migration = %d, want 1", got)
	}
	if _, err := provider.UpTo(ctx, 28); err != nil {
		t.Fatalf("up to 0028 again: %v", err)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_ask_answers`); got != 0 {
		t.Errorf("lado_ask_answers has %d rows after going up again, want none", got)
	}
	mustExec(t, db, insert("a-1", "needs_input", "answered", "main"))
}
