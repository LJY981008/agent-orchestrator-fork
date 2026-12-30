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

// The rule case migration (#278) makes lado_rule_proposals again with the
// case, means and filing columns, the issue kind and the superseded state,
// keeping every row and the defaults of the old ones. An approved issue
// proposal holds its key until closed_at. The runs take three counts. The
// down migration drops the issue proposals and turns superseded into stale;
// going up again keeps the rest.
func TestLadoMigrateRuleCases(t *testing.T) {
	ctx := context.Background()
	version := ladoMigrationVersion(t, "lado_rule_cases")
	db := openLadoDatabase(t, 1)
	provider := ladoMigrationProvider(t, db)
	if _, err := provider.DownTo(ctx, version-1); err != nil {
		t.Fatalf("down to %d: %v", version-1, err)
	}
	insertLadoExecutionFixture(t, db)
	old := func(id, kind, state, key string) {
		t.Helper()
		decided, target, project, scope, scopeID := "NULL", "''", "'p'", "'project'", "'p'"
		if state != "pending" {
			decided = "CURRENT_TIMESTAMP"
		}
		if kind == "retire" {
			target, project, scope, scopeID = "'rule'", "''", "'global'", "''"
		}
		mustExec(t, db, `INSERT INTO lado_rule_proposals (id, project_id, kind, state, proposal_key, scope, scope_id, name,
			instruction, target_rule_id, target_version, evidence_json, created_at, decided_at, decided_actor, rule_id)
			VALUES ('`+id+`', `+project+`, '`+kind+`', '`+state+`', '`+key+`', `+scope+`, `+scopeID+`, 'n', 'i', `+target+`,
			CASE WHEN '`+kind+`' = 'retire' THEN 2 ELSE 0 END, '[{"kind":"review"}]', CURRENT_TIMESTAMP, `+decided+`, 'a', 'r')`)
	}
	old("old-pending", "add", "pending", "k-pending")
	old("old-approved", "add", "approved", "k-approved")
	old("old-rejected", "add", "rejected", "k-rejected")
	old("old-stale", "add", "stale", "k-stale")
	old("old-retire", "retire", "pending", "retire:rule:v2")
	mustExec(t, db, `INSERT INTO lado_rule_proposal_runs (id, project_id, run_trigger, state, calls, started_at, finished_at)
		VALUES ('run-old', 'p', 'schedule', 'done', 3, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)
	if _, err := provider.UpTo(ctx, version); err != nil {
		t.Fatalf("up to %d: %v", version, err)
	}

	newColumns := []string{"role", "case_json", "means", "change_text", "check_json", "ruled_out_json", "filing_state",
		"task_id", "issue_ref", "plan_requested_at", "plan_attempts", "plan_error", "closed_at", "rejudge_attempts"}
	if got := tableColumns(t, db, "lado_rule_proposals"); len(got) < len(newColumns) || !slices.Equal(got[len(got)-len(newColumns):], newColumns) {
		t.Fatalf("lado_rule_proposals columns = %v, want %v last", got, newColumns)
	}
	if got := tableColumns(t, db, "lado_rule_proposal_runs"); !slices.Equal(got[len(got)-3:], []string{"skipped_signals", "corrections", "rejudged"}) {
		t.Fatalf("lado_rule_proposal_runs columns = %v", got)
	}
	for index, want := range map[string][]string{
		"lado_rule_proposals_open_key":   {"project_id", "proposal_key"},
		"lado_rule_proposals_by_project": {"project_id", "created_at"},
		"lado_rule_proposals_by_state":   {"state", "created_at"},
	} {
		if got := ladoIndexColumns(t, db, index); !slices.Equal(got, want) {
			t.Errorf("%s columns = %v, want %v", index, got, want)
		}
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_rule_proposals
		WHERE enforcement = 'prompt' AND evidence_json = '[{"kind":"review"}]' AND decided_actor = 'a' AND rule_id = 'r'
		AND role = '' AND case_json = '{}' AND means = '' AND change_text = '' AND check_json = '{}' AND ruled_out_json = '[]'
		AND filing_state = '' AND task_id IS NULL AND issue_ref = '' AND plan_requested_at IS NULL AND plan_attempts = 0
		AND plan_error = '' AND closed_at IS NULL AND rejudge_attempts = 0`); got != 5 {
		t.Errorf("old rows kept with the new defaults = %d, want 5", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_rule_proposal_runs
		WHERE id = 'run-old' AND calls = 3 AND skipped_signals = 0 AND corrections IS NULL AND rejudged = 0`); got != 1 {
		t.Error("the old run is not kept with zero counts and no corrections")
	}

	issue := func(id, state, key, closed string) string {
		decided := "NULL"
		if state != "pending" {
			decided = "CURRENT_TIMESTAMP"
		}
		return `INSERT INTO lado_rule_proposals (id, project_id, kind, state, proposal_key, scope, scope_id, name, enforcement,
			means, filing_state, created_at, decided_at, closed_at)
			VALUES ('` + id + `', 'p', 'issue', '` + state + `', '` + key + `', 'project', 'p', 'n', '', 'tool_gate',
			CASE WHEN '` + state + `' = 'approved' THEN 'filed' ELSE '' END, CURRENT_TIMESTAMP, ` + decided + `, ` + closed + `)`
	}
	mustExec(t, db, issue("issue-open", "approved", "k-issue", "NULL"))
	mustExec(t, db, issue("issue-closed", "approved", "k-closed", "CURRENT_TIMESTAMP"))
	mustExec(t, db, issue("issue-closed-2", "approved", "k-closed", "CURRENT_TIMESTAMP"))
	mustExec(t, db, issue("issue-pending", "pending", "k-closed", "NULL"))
	mustExec(t, db, `UPDATE lado_rule_proposals SET state = 'superseded', decided_at = CURRENT_TIMESTAMP WHERE id = 'old-pending'`)
	mustExec(t, db, `INSERT INTO lado_rule_proposals (id, project_id, kind, state, proposal_key, scope, scope_id, name, instruction, created_at)
		VALUES ('add-again', 'p', 'add', 'pending', 'k-pending', 'project', 'p', 'n', 'i', CURRENT_TIMESTAMP)`)
	mustExec(t, db, `PRAGMA foreign_keys = ON`)
	mustExec(t, db, `UPDATE lado_rule_proposals SET task_id = 'task' WHERE id = 'issue-open'`)
	for name, query := range map[string]string{
		"a second open issue of a key":       issue("issue-2", "pending", "k-issue", "NULL"),
		"an issue without a means":           `UPDATE lado_rule_proposals SET means = '' WHERE id = 'issue-open'`,
		"an issue with an enforcement":       `UPDATE lado_rule_proposals SET enforcement = 'prompt' WHERE id = 'issue-open'`,
		"an add without prompt":              `UPDATE lado_rule_proposals SET enforcement = '' WHERE id = 'add-again'`,
		"an add with a filing state":         `UPDATE lado_rule_proposals SET filing_state = 'filing' WHERE id = 'add-again'`,
		"an add closed":                      `UPDATE lado_rule_proposals SET closed_at = CURRENT_TIMESTAMP WHERE id = 'old-approved'`,
		"a pending issue closed":             `UPDATE lado_rule_proposals SET closed_at = CURRENT_TIMESTAMP WHERE id = 'issue-pending'`,
		"an unknown filing state":            `UPDATE lado_rule_proposals SET filing_state = 'sent' WHERE id = 'issue-open'`,
		"a superseded proposal without time": `UPDATE lado_rule_proposals SET state = 'superseded' WHERE id = 'add-again'`,
		"a bad case":                         `UPDATE lado_rule_proposals SET case_json = '{' WHERE id = 'add-again'`,
		"negative plan attempts":             `UPDATE lado_rule_proposals SET plan_attempts = -1 WHERE id = 'issue-open'`,
		"negative rejudge attempts":          `UPDATE lado_rule_proposals SET rejudge_attempts = -1 WHERE id = 'add-again'`,
		"a task that is missing":             `UPDATE lado_rule_proposals SET task_id = 'missing' WHERE id = 'issue-open'`,
		"negative skipped signals":           `UPDATE lado_rule_proposal_runs SET skipped_signals = -1 WHERE id = 'run-old'`,
		"negative corrections":               `UPDATE lado_rule_proposal_runs SET corrections = -1 WHERE id = 'run-old'`,
		"negative rejudged":                  `UPDATE lado_rule_proposal_runs SET rejudged = -1 WHERE id = 'run-old'`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	mustExec(t, db, `UPDATE lado_rule_proposals SET closed_at = CURRENT_TIMESTAMP WHERE id = 'issue-open'`)
	mustExec(t, db, issue("issue-again", "pending", "k-issue", "NULL"))
	mustExec(t, db, `UPDATE lado_rule_proposal_runs SET corrections = 4, skipped_signals = 2, rejudged = 1 WHERE id = 'run-old'`)

	if _, err := provider.DownTo(ctx, version-1); err != nil {
		t.Fatalf("down to %d: %v", version-1, err)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_rule_proposals`); got != 6 {
		t.Errorf("proposals after the down migration = %d, want the 6 that are not issues", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_rule_proposals WHERE id = 'old-pending' AND state = 'stale'`); got != 1 {
		t.Error("the superseded proposal is not stale after the down migration")
	}
	if got := tableColumns(t, db, "lado_rule_proposal_runs"); slices.Contains(got, "corrections") {
		t.Fatalf("lado_rule_proposal_runs columns after the down migration = %v", got)
	}
	if _, err := provider.UpTo(ctx, version); err != nil {
		t.Fatalf("up to %d again: %v", version, err)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_rule_proposals`); got != 6 {
		t.Errorf("proposals after going up again = %d, want 6", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_rule_proposal_runs WHERE id = 'run-old' AND calls = 3 AND corrections IS NULL`); got != 1 {
		t.Error("the run is not kept after going up again")
	}
}
