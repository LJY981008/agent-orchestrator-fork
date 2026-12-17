//go:build !race

package sqlite

import (
	"context"
	"slices"
	"strconv"
	"testing"
)

// The test file keeps one top-level test: the sqlite-race CI shards split
// this package's tests by measured time, and every migration test opens a
// whole database (knowledge note sqlite-race-shard-shift).

// The report questions migration (#191) creates lado_report_questions with
// its checks and two indexes, without a foreign key, and makes
// lado_ask_answers again so its kind takes report_question: the rows of the
// three earlier kinds and both indexes stay. The down migration removes the
// report_question records, brings back the earlier check and drops
// lado_report_questions.
func TestLadoMigrateReportQuestions(t *testing.T) {
	ctx := context.Background()
	version := ladoMigrationVersion(t, "lado_report_questions")
	db := openLadoDatabase(t, 1)
	if got := appliedVersion(t, db, ladoVersionTable); got < version {
		t.Fatalf("%s = %d, want at least %d", ladoVersionTable, got, version)
	}
	provider := ladoMigrationProvider(t, db)
	if _, err := provider.DownTo(ctx, version-1); err != nil {
		t.Fatalf("down below the report questions migration: %v", err)
	}
	if tableExists(t, db, "lado_report_questions") {
		t.Fatal("lado_report_questions exists before the migration")
	}
	insertAnswer := func(id, kind, outcome, answer string) string {
		return `INSERT INTO lado_ask_answers (id, project_id, session_id, ask_key, kind, outcome, task_id, issue, question, answer, created_at)
			VALUES ('` + id + `', 'p', 's', 'key-` + id + `', '` + kind + `', '` + outcome + `', 'task', 7, 'q-` + id + `', '` + answer + `', '2026-12-17 01:02:03')`
	}
	mustExec(t, db, insertAnswer("a-1", "needs_input", "answered", "main"))
	mustExec(t, db, insertAnswer("a-2", "chat_approval", "answered", "allow"))
	mustExec(t, db, insertAnswer("a-3", "chat_input", "resolved", ""))
	if _, err := db.Exec(insertAnswer("a-x", "report_question", "resolved", "")); err == nil {
		t.Fatal("report_question was accepted before the migration")
	}
	snapshot := func() []string {
		t.Helper()
		rows, err := db.Query(`SELECT id || '|' || project_id || '|' || session_id || '|' || ask_key || '|' || kind || '|' || outcome || '|' ||
			task_id || '|' || issue || '|' || question || '|' || answer || '|' || created_at FROM lado_ask_answers WHERE id LIKE 'a-%' ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := snapshot()
	if len(before) != 3 {
		t.Fatalf("rows before = %v", before)
	}

	if _, err := provider.UpTo(ctx, version); err != nil {
		t.Fatalf("up to the report questions migration: %v", err)
	}
	if got := snapshot(); !slices.Equal(got, before) {
		t.Fatalf("lado_ask_answers rows after the migration = %v, want %v", got, before)
	}
	if got := tableColumns(t, db, "lado_report_questions"); !slices.Equal(got, []string{
		"id", "report_id", "project_id", "session_id", "task_id", "issue", "position", "question", "created_at",
	}) {
		t.Fatalf("lado_report_questions columns = %v", got)
	}
	for index, want := range map[string][]string{
		"lado_report_questions_project": {"project_id", "created_at"},
		"lado_report_questions_session": {"session_id", "question"},
		"lado_ask_answers_project":      {"project_id", "created_at"},
		"lado_ask_answers_session":      {"session_id", "ask_key", "created_at"},
	} {
		if got := ladoIndexColumns(t, db, index); !slices.Equal(got, want) {
			t.Errorf("%s columns = %v, want %v", index, got, want)
		}
	}
	for _, table := range []string{"lado_report_questions", "lado_ask_answers"} {
		if got := countRows(t, db, `SELECT COUNT(*) FROM pragma_foreign_key_list('`+table+`')`); got != 0 {
			t.Errorf("%s has %d foreign keys, want none", table, got)
		}
	}
	if tableExists(t, db, "lado_ask_answers_new") {
		t.Error("lado_ask_answers_new was left behind")
	}
	mustExec(t, db, insertAnswer("a-4", "report_question", "answered", "follow up"))
	mustExec(t, db, insertAnswer("a-5", "report_question", "resolved", ""))
	for name, query := range map[string]string{
		"another kind":      insertAnswer("a-6", "verify_confirm", "answered", "x"),
		"a resolved answer": insertAnswer("a-7", "report_question", "resolved", "x"),
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("lado_ask_answers took %s", name)
		}
	}

	insertQuestion := func(id string, position int, question string) string {
		return `INSERT INTO lado_report_questions (id, report_id, project_id, session_id, position, question, created_at)
			VALUES ('` + id + `', 'rep', 'p', 's', ` + strconv.Itoa(position) + `, '` + question + `', CURRENT_TIMESTAMP)`
	}
	mustExec(t, db, insertQuestion("q-1", 0, "follow up?"))
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_report_questions WHERE id = 'q-1' AND task_id = '' AND issue = 0`); got != 1 {
		t.Error("the defaults are not an empty task and issue 0")
	}
	for name, query := range map[string]string{
		"a second id":       insertQuestion("q-1", 1, "again"),
		"an empty id":       insertQuestion("", 0, "x"),
		"an empty question": insertQuestion("q-2", 0, ""),
		"a negative place":  insertQuestion("q-3", -1, "x"),
		"an empty report":   `UPDATE lado_report_questions SET report_id = '' WHERE id = 'q-1'`,
		"a negative issue":  `UPDATE lado_report_questions SET issue = -1 WHERE id = 'q-1'`,
		"no time":           `UPDATE lado_report_questions SET created_at = NULL WHERE id = 'q-1'`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("lado_report_questions took %s", name)
		}
	}

	if _, err := provider.DownTo(ctx, version-1); err != nil {
		t.Fatalf("down again: %v", err)
	}
	if tableExists(t, db, "lado_report_questions") {
		t.Fatal("lado_report_questions survived the down migration")
	}
	if got := snapshot(); !slices.Equal(got, before) {
		t.Fatalf("lado_ask_answers rows after the down migration = %v, want only the earlier kinds %v", got, before)
	}
	if _, err := db.Exec(insertAnswer("a-8", "report_question", "resolved", "")); err == nil {
		t.Error("report_question was accepted after the down migration")
	}
	for _, index := range []string{"lado_ask_answers_project", "lado_ask_answers_session"} {
		if len(ladoIndexColumns(t, db, index)) == 0 {
			t.Errorf("%s is missing after the down migration", index)
		}
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
	mustExec(t, db, insertAnswer("a-9", "report_question", "resolved", ""))
}
