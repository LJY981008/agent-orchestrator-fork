//go:build !race

package sqlite

import (
	"context"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The test file keeps one top-level test: the sqlite-race CI shards split
// this package's tests by measured time, and every migration test opens a
// whole database (knowledge note sqlite-race-shard-shift).

// ladoMigrationVersion reads the version of the LADO migration whose file name
// ends in _<name>.sql, so the test follows a renumbered file.
func ladoMigrationVersion(t *testing.T, name string) int64 {
	t.Helper()
	entries, err := os.ReadDir("migrations_lado")
	if err != nil {
		t.Fatalf("read LADO migrations: %v", err)
	}
	for _, entry := range entries {
		prefix, rest, ok := strings.Cut(entry.Name(), "_")
		if !ok || rest != name+".sql" {
			continue
		}
		version, err := strconv.ParseInt(prefix, 10, 64)
		if err != nil {
			t.Fatalf("LADO migration %s has no numeric prefix", entry.Name())
		}
		return version
	}
	t.Fatalf("no LADO migration named %s", name)
	return 0
}

// The rule proposal migration (#125) creates four tables without a change
// trigger: the settings row, the proposals with a key a pending or rejected
// proposal holds per project, the runs, and the rule hits that go with their
// rule. Its down migration drops only those; going up again brings them back
// empty.
func TestLadoMigrateRuleProposals(t *testing.T) {
	ctx := context.Background()
	version := ladoMigrationVersion(t, "lado_rule_proposals")
	db := openLadoDatabase(t, 1)
	if got := appliedVersion(t, db, ladoVersionTable); got != latestLadoMigration(t) || got < version {
		t.Fatalf("%s = %d, want the latest, at least %d", ladoVersionTable, got, version)
	}
	tables := []string{"lado_rule_proposal_settings", "lado_rule_proposals", "lado_rule_proposal_runs", "lado_rule_proposal_hits"}
	for _, table := range tables {
		if got := countRows(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND tbl_name = '`+table+`'`); got != 0 {
			t.Errorf("%s has %d triggers, want none", table, got)
		}
	}
	wantProposal := []string{"id", "project_id", "kind", "state", "proposal_key", "scope", "scope_id", "name", "category",
		"instruction", "enforcement", "target_rule_id", "target_version", "evidence_json", "critiques_json", "related_json",
		"run_id", "created_at", "decided_at", "decided_actor", "decision_reason", "rule_id",
		// The rule case migration (#278) adds the rest.
		"role", "case_json", "means", "change_text", "check_json", "ruled_out_json", "filing_state", "task_id", "issue_ref",
		"plan_requested_at", "plan_attempts", "plan_error", "closed_at", "rejudge_attempts"}
	if got := tableColumns(t, db, "lado_rule_proposals"); !slices.Equal(got, wantProposal) {
		t.Fatalf("lado_rule_proposals columns = %v", got)
	}
	if got := ladoIndexColumns(t, db, "lado_rule_proposals_open_key"); !slices.Equal(got, []string{"project_id", "proposal_key"}) {
		t.Errorf("open key index columns = %v", got)
	}
	wantRun := []string{"id", "project_id", "run_trigger", "state", "reason", "calls", "signals", "signals_sha256", "prs",
		"candidates", "proposed", "refuted_json", "error", "started_at", "finished_at", "skipped_signals", "corrections", "rejudged"}
	if got := tableColumns(t, db, "lado_rule_proposal_runs"); !slices.Equal(got, wantRun) {
		t.Fatalf("lado_rule_proposal_runs columns = %v", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM pragma_foreign_key_list('lado_rule_proposal_hits')
		WHERE "table" = 'lado_rules' AND on_delete = 'CASCADE'`); got != 1 {
		t.Errorf("lado_rule_proposal_hits has %d cascading keys to lado_rules, want 1", got)
	}

	insert := func(id, project, key, state string) string {
		decided := "NULL"
		if state != "pending" {
			decided = "CURRENT_TIMESTAMP"
		}
		return `INSERT INTO lado_rule_proposals (id, project_id, kind, state, proposal_key, scope, scope_id, name, instruction, created_at, decided_at)
			VALUES ('` + id + `', '` + project + `', 'add', '` + state + `', '` + key + `', 'project', '` + project + `', 'n', 'i', CURRENT_TIMESTAMP, ` + decided + `)`
	}
	mustExec(t, db, insert("p-1", "a", "wrap-errors", "pending"))
	mustExec(t, db, insert("p-2", "b", "wrap-errors", "pending"))
	mustExec(t, db, insert("p-3", "a", "check-length", "approved"))
	mustExec(t, db, insert("p-4", "a", "check-length", "approved"))
	mustExec(t, db, insert("p-5", "a", "check-length", "pending"))
	mustExec(t, db, insert("p-6", "a", "old", "stale"))
	mustExec(t, db, insert("p-7", "a", "old", "rejected"))
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_rule_proposals
		WHERE id = 'p-1' AND enforcement = 'prompt' AND evidence_json = '[]' AND critiques_json = '[]' AND related_json = '[]'
		AND target_rule_id = '' AND target_version = 0 AND run_id = '' AND rule_id = ''`); got != 1 {
		t.Error("the defaults are not prompt, empty lists and empty references")
	}
	mustExec(t, db, `INSERT INTO lado_rule_proposals (id, kind, state, proposal_key, scope, name, target_rule_id, target_version, created_at)
		VALUES ('r-1', 'retire', 'pending', 'retire:x:v2', 'global', 'x', 'x', 2, CURRENT_TIMESTAMP)`)
	for name, query := range map[string]string{
		"a second pending key":         insert("p-8", "a", "wrap-errors", "pending"),
		"a pending key of a rejection": insert("p-9", "a", "old", "pending"),
		"a second rejected key":        insert("p-10", "a", "old", "rejected"),
		"an empty key":                 insert("p-11", "a", "", "pending"),
		"an add without a project":     insert("p-12", "", "k", "pending"),
		"an unknown state":             insert("p-13", "a", "k2", "open"),
		"a pending decision":           `UPDATE lado_rule_proposals SET decided_at = CURRENT_TIMESTAMP WHERE id = 'p-1'`,
		"a decision without a time":    `UPDATE lado_rule_proposals SET state = 'rejected' WHERE id = 'p-2'`,
		"a validator rule":             `UPDATE lado_rule_proposals SET enforcement = 'validator' WHERE id = 'p-1'`,
		"a task scope":                 `UPDATE lado_rule_proposals SET scope = 'task' WHERE id = 'p-1'`,
		"a global scope with an id":    `UPDATE lado_rule_proposals SET scope = 'global' WHERE id = 'p-1'`,
		"bad evidence":                 `UPDATE lado_rule_proposals SET evidence_json = '[' WHERE id = 'p-1'`,
		"a retire without a target":    `UPDATE lado_rule_proposals SET target_version = 0 WHERE id = 'r-1'`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}

	runInsert := func(id, state, finished string) string {
		return `INSERT INTO lado_rule_proposal_runs (id, project_id, run_trigger, state, started_at, finished_at)
			VALUES ('` + id + `', 'a', 'schedule', '` + state + `', CURRENT_TIMESTAMP, ` + finished + `)`
	}
	mustExec(t, db, runInsert("run-1", "running", "NULL"))
	mustExec(t, db, runInsert("run-2", "nothing_to_do", "CURRENT_TIMESTAMP"))
	for name, query := range map[string]string{
		"a running run with an end":  runInsert("run-3", "running", "CURRENT_TIMESTAMP"),
		"a finished run without end": runInsert("run-4", "done", "NULL"),
		"an unknown state":           runInsert("run-5", "stopped", "CURRENT_TIMESTAMP"),
		"a short hash":               `UPDATE lado_rule_proposal_runs SET signals_sha256 = 'abc' WHERE id = 'run-2'`,
		"negative calls":             `UPDATE lado_rule_proposal_runs SET calls = -1 WHERE id = 'run-2'`,
		"an unknown trigger":         `UPDATE lado_rule_proposal_runs SET run_trigger = 'cron' WHERE id = 'run-2'`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("run: %s was accepted", name)
		}
	}
	mustExec(t, db, `INSERT INTO lado_rule_proposal_settings (id, settings_json, updated_at) VALUES (1, '{}', CURRENT_TIMESTAMP)`)
	if _, err := db.Exec(`INSERT INTO lado_rule_proposal_settings (id, settings_json, updated_at) VALUES (2, '{}', CURRENT_TIMESTAMP)`); err == nil {
		t.Error("a second settings row was accepted")
	}
	mustExec(t, db, `PRAGMA foreign_keys = ON`)
	mustExec(t, db, `INSERT INTO lado_rules (id, builtin, protected, created_at) VALUES ('lado-rule-hit', 0, 0, CURRENT_TIMESTAMP)`)
	mustExec(t, db, `INSERT INTO lado_rule_proposal_hits (rule_id, last_hit_at) VALUES ('lado-rule-hit', CURRENT_TIMESTAMP)`)
	if _, err := db.Exec(`INSERT INTO lado_rule_proposal_hits (rule_id, last_hit_at) VALUES ('missing', CURRENT_TIMESTAMP)`); err == nil {
		t.Error("a hit of a missing rule was accepted")
	}
	mustExec(t, db, `DELETE FROM lado_rules WHERE id = 'lado-rule-hit'`)
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_rule_proposal_hits`); got != 0 {
		t.Errorf("%d hits survived their rule", got)
	}

	insertLadoAuditFixture(t, db, "kept")
	provider := ladoMigrationProvider(t, db)
	if _, err := provider.DownTo(ctx, version-1); err != nil {
		t.Fatalf("down to %d: %v", version-1, err)
	}
	if got := appliedVersion(t, db, ladoVersionTable); got >= version {
		t.Fatalf("%s after the down migration = %d, want below %d", ladoVersionTable, got, version)
	}
	for _, table := range tables {
		if tableExists(t, db, table) {
			t.Fatalf("%s survived the down migration", table)
		}
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_audit_events WHERE subject_id = 'kept'`); got != 1 {
		t.Fatalf("earlier rows after the down migration = %d, want 1", got)
	}
	if _, err := provider.UpTo(ctx, version); err != nil {
		t.Fatalf("up to %d again: %v", version, err)
	}
	for _, table := range tables {
		if got := countRows(t, db, `SELECT COUNT(*) FROM `+table); got != 0 {
			t.Errorf("%s has %d rows after going up again, want none", table, got)
		}
	}
	mustExec(t, db, insert("p-1", "a", "wrap-errors", "pending"))
}
