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

// The rule operation migration (#124) gives every rule version an operation,
// enforce unless set, and creates lado_rule_outcomes with its checks, its
// unique key and its two indexes. An outcome publishes a lado_rule_outcomes
// change in its execution's project when it is recorded, when its outcome,
// code, operation or summary changes and when it is removed, and nothing
// else: not a fix request, not a write of the same values and never the
// lado_rules kind. The down migration drops the table and the column; going
// up again reads the versions written meanwhile as enforce.
func TestLadoMigrateRuleOperation(t *testing.T) {
	ctx := context.Background()
	version := ladoMigrationVersion(t, "lado_rule_operation")
	db := openLadoDatabase(t, 1)
	if got := appliedVersion(t, db, ladoVersionTable); got < version {
		t.Fatalf("%s = %d, want at least %d", ladoVersionTable, got, version)
	}
	if got := tableColumns(t, db, "lado_rule_outcomes"); !slices.Equal(got, []string{
		"id", "rule_id", "rule_version_id", "operation", "task_id", "execution_session_id", "pr_url", "head_sha",
		"item_kind", "outcome", "code", "summary", "fix_requested", "created_at", "updated_at",
	}) {
		t.Fatalf("lado_rule_outcomes columns = %v", got)
	}
	if got := tableColumns(t, db, "lado_rule_versions"); got[len(got)-1] != "operation" {
		t.Fatalf("lado_rule_versions columns = %v, want operation last", got)
	}
	for index, want := range map[string][]string{
		"lado_rule_outcomes_by_rule":      {"rule_id", "operation", "created_at"},
		"lado_rule_outcomes_by_execution": {"execution_session_id", "pr_url", "rule_id"},
	} {
		if got := ladoIndexColumns(t, db, index); !slices.Equal(got, want) {
			t.Errorf("%s columns = %v, want %v", index, got, want)
		}
	}
	for _, name := range []string{"lado_cdc_rule_outcomes_insert", "lado_cdc_rule_outcomes_update", "lado_cdc_rule_outcomes_delete"} {
		if !triggerExists(t, db, name) {
			t.Fatalf("trigger %s is missing", name)
		}
	}

	mustExec(t, db, `INSERT INTO projects (id, path, registered_at) VALUES ('p', '/p', CURRENT_TIMESTAMP)`)
	mustExec(t, db, `INSERT INTO projects (id, path, registered_at) VALUES ('other', '/other', CURRENT_TIMESTAMP)`)
	// Both projects have LADO mode on, so a lado_rules change would show in
	// each of them.
	mustExec(t, db, `INSERT INTO lado_project_settings (project_id, lado_mode, updated_at) VALUES ('p', 1, CURRENT_TIMESTAMP)`)
	mustExec(t, db, `INSERT INTO lado_project_settings (project_id, lado_mode, updated_at) VALUES ('other', 1, CURRENT_TIMESTAMP)`)
	insertLadoExecutionFixture(t, db)
	hash := strings.Repeat("a", 64)
	mustExec(t, db, `INSERT INTO lado_rules (id, builtin, protected, created_at) VALUES ('rule', 0, 0, CURRENT_TIMESTAMP)`)
	mustExec(t, db, `INSERT INTO lado_rule_versions (id, rule_id, number, name, enforcement_json, sha256, actor, created_at)
		VALUES ('rule-v1', 'rule', 1, 'Rule', '["validator"]', ?, 'lado', CURRENT_TIMESTAMP)`, hash)
	mustExec(t, db, `INSERT INTO lado_rule_versions (id, rule_id, number, name, enforcement_json, sha256, actor, created_at, operation)
		VALUES ('rule-v2', 'rule', 2, 'Rule', '["validator"]', ?, 'lado', CURRENT_TIMESTAMP, 'observe')`, hash)
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_rule_versions WHERE id = 'rule-v1' AND operation = 'enforce'`); got != 1 {
		t.Error("a version written without an operation does not read as enforce")
	}

	var seq int64
	if err := db.QueryRow(`SELECT COALESCE(MAX(seq), 0) FROM change_log`).Scan(&seq); err != nil {
		t.Fatal(err)
	}
	step := func(statement string, want int) {
		t.Helper()
		mustExec(t, db, statement)
		var got, all int
		var last int64
		if err := db.QueryRow(`SELECT COUNT(*), COALESCE(MAX(seq), ?) FROM change_log
			WHERE seq > ? AND project_id = 'p' AND session_id IS NULL AND event_type = 'session_updated'
			  AND json_extract(payload, '$.kind') = 'lado_rule_outcomes'
			  AND json_extract(payload, '$.ruleId') = 'rule' AND json_extract(payload, '$.projectId') = 'p'`, seq, seq).Scan(&got, &last); err != nil {
			t.Fatalf("%s: read change_log: %v", statement, err)
		}
		if err := db.QueryRow(`SELECT COUNT(*) FROM change_log WHERE seq > ?`, seq).Scan(&all); err != nil {
			t.Fatalf("%s: read change_log: %v", statement, err)
		}
		if got != want || all != want {
			t.Fatalf("%s: %d outcome changes of %d, want %d", statement, got, all, want)
		}
		seq = max(seq, last)
	}
	insert := func(id, head, operation, outcome string) string {
		return `INSERT INTO lado_rule_outcomes (id, rule_id, rule_version_id, operation, task_id, execution_session_id, pr_url,
			head_sha, item_kind, outcome, code, summary, created_at, updated_at)
			VALUES ('` + id + `', 'rule', 'rule-v2', '` + operation + `', 'task', 'session', 'https://github.com/o/r/pull/1',
			'` + head + `', 'commit_messages', '` + outcome + `', 'commit_messages_failed', 'x', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`
	}
	step(insert("o-1", "h1", "observe", "fail"), 1)
	step(`UPDATE lado_rule_outcomes SET outcome = 'fail', code = 'commit_messages_failed', summary = 'x', updated_at = CURRENT_TIMESTAMP WHERE id = 'o-1'`, 0)
	step(`UPDATE lado_rule_outcomes SET fix_requested = 1 WHERE id = 'o-1'`, 0)
	step(`UPDATE lado_rule_outcomes SET summary = 'y' WHERE id = 'o-1'`, 1)
	step(`UPDATE lado_rule_outcomes SET outcome = 'confirm' WHERE id = 'o-1'`, 1)
	step(`UPDATE lado_rule_outcomes SET code = 'other' WHERE id = 'o-1'`, 1)
	step(`UPDATE lado_rule_outcomes SET operation = 'enforce' WHERE id = 'o-1'`, 1)
	step(`DELETE FROM lado_rule_outcomes WHERE id = 'o-1'`, 1)
	step(insert("o-2", "h2", "enforce", "confirm"), 1)

	for name, query := range map[string]string{
		"a second row of the same key": insert("o-3", "h2", "enforce", "fail"),
		"an empty id":                  insert("", "h3", "enforce", "fail"),
		"an empty head":                insert("o-4", "", "enforce", "fail"),
		"an unknown operation":         insert("o-5", "h3", "audit", "fail"),
		"a passing outcome":            insert("o-6", "h3", "enforce", "pass"),
		"an info outcome":              insert("o-7", "h3", "enforce", "info"),
		"an empty item":                `UPDATE lado_rule_outcomes SET item_kind = '' WHERE id = 'o-2'`,
		"a fix request of 2":           `UPDATE lado_rule_outcomes SET fix_requested = 2 WHERE id = 'o-2'`,
		"an outcome of no execution":   `UPDATE lado_rule_outcomes SET execution_session_id = 'missing' WHERE id = 'o-2'`,
		"an outcome of no version":     `UPDATE lado_rule_outcomes SET rule_version_id = 'missing' WHERE id = 'o-2'`,
		"a version of no operation":    `UPDATE lado_rule_versions SET operation = 'audit' WHERE id = 'rule-v1'`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}

	provider := ladoMigrationProvider(t, db)
	if _, err := provider.DownTo(ctx, version-1); err != nil {
		t.Fatalf("down to %d: %v", version-1, err)
	}
	if tableExists(t, db, "lado_rule_outcomes") {
		t.Fatal("lado_rule_outcomes survived the down migration")
	}
	if got := tableColumns(t, db, "lado_rule_versions"); slices.Contains(got, "operation") {
		t.Fatalf("lado_rule_versions columns after the down migration = %v", got)
	}
	mustExec(t, db, `INSERT INTO lado_rule_versions (id, rule_id, number, name, enforcement_json, sha256, actor, created_at)
		VALUES ('rule-v3', 'rule', 3, 'Rule', '["validator"]', ?, 'lado', CURRENT_TIMESTAMP)`, hash)
	if _, err := provider.UpTo(ctx, version); err != nil {
		t.Fatalf("up to %d again: %v", version, err)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_rule_versions WHERE operation = 'enforce'`); got != 3 {
		t.Errorf("versions read as enforce after going up again = %d, want 3", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_rule_outcomes`); got != 0 {
		t.Errorf("lado_rule_outcomes has %d rows after going up again, want none", got)
	}
}
