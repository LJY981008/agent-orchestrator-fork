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

// The completion migration (#122) creates lado_completion_checks with its
// checks, one check per execution and report, and no change trigger; stores
// the observe settings row; and rebuilds lado_stage_agents so its stage check
// takes completion, keeping every row. Its down migration drops the two
// tables and rebuilds lado_stage_agents with the old check, keeping every
// row but the completion stage's; going up again brings the settings row
// back and the checks table empty.
func TestLadoMigrateCompletion(t *testing.T) {
	ctx := context.Background()
	version := ladoMigrationVersion(t, "lado_completion")
	db := openLadoDatabase(t, 1)
	if got := appliedVersion(t, db, ladoVersionTable); got < version {
		t.Fatalf("%s = %d, want at least %d", ladoVersionTable, got, version)
	}
	if got := tableColumns(t, db, "lado_completion_checks"); !slices.Equal(got, []string{
		"id", "task_id", "execution_session_id", "report_id", "reported_at", "mode", "role", "part_id",
		"heads_json", "dirty_json", "conditions_json", "state", "result", "summary", "missing_json", "escalation",
		"judge_session_id", "judge_sessions_json", "judge_model", "judge_effort", "judge_attempts", "rating",
		"created_at", "started_at", "judged_at", "rated_at",
	}) {
		t.Fatalf("lado_completion_checks columns = %v", got)
	}
	for index, want := range map[string][]string{
		"lado_completion_checks_by_task":    {"task_id", "created_at"},
		"lado_completion_checks_by_session": {"execution_session_id", "created_at"},
		"lado_completion_checks_by_time":    {"created_at"},
		"lado_completion_checks_open":       {"state", "created_at"},
	} {
		if got := ladoIndexColumns(t, db, index); !slices.Equal(got, want) {
			t.Errorf("%s columns = %v, want %v", index, got, want)
		}
	}
	for _, table := range []string{"lado_completion_checks", "lado_completion_settings", "lado_stage_agents"} {
		if got := countRows(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND tbl_name = '`+table+`'`); got != 0 {
			t.Errorf("%s has %d triggers, want none", table, got)
		}
	}

	// The settings row: observe, parts off, 5 checks, a mode time.
	var mode string
	var parts, maxChecks int
	var since string
	if err := db.QueryRow(`SELECT mode, parts, max_checks, mode_since FROM lado_completion_settings WHERE id = 1`).Scan(&mode, &parts, &maxChecks, &since); err != nil {
		t.Fatalf("read the settings row: %v", err)
	}
	if mode != "observe" || parts != 0 || maxChecks != 5 || since == "" {
		t.Fatalf("settings row = %s %d %d %q, want observe 0 5 and a time", mode, parts, maxChecks, since)
	}
	for name, query := range map[string]string{
		"a second settings row": `INSERT INTO lado_completion_settings (id, mode, parts, max_checks, mode_since, updated_at) VALUES (2, 'off', 0, 5, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		"an unknown mode":       `UPDATE lado_completion_settings SET mode = 'strict'`,
		"0 checks":              `UPDATE lado_completion_settings SET max_checks = 0`,
		"11 checks":             `UPDATE lado_completion_settings SET max_checks = 11`,
		"parts 2":               `UPDATE lado_completion_settings SET parts = 2`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}

	insertLadoExecutionFixture(t, db)
	insert := func(id, report, state, escalation string) string {
		return `INSERT INTO lado_completion_checks (id, task_id, execution_session_id, report_id, reported_at, mode,
			heads_json, conditions_json, state, escalation, created_at)
			VALUES ('` + id + `', 'task', 'session', '` + report + `', CURRENT_TIMESTAMP, 'enforce',
			'{"":"aaaa"}', '[]', '` + state + `', '` + escalation + `', CURRENT_TIMESTAMP)`
	}
	mustExec(t, db, insert("c-1", "r1", "waiting", ""))
	mustExec(t, db, insert("c-2", "r2", "escalated", "same_reason"))
	mustExec(t, db, insert("c-3", "r3", "accepted", "max_checks"))
	var dirty, missing, sessions string
	if err := db.QueryRow(`SELECT dirty_json, missing_json, judge_sessions_json FROM lado_completion_checks WHERE id = 'c-1'`).Scan(&dirty, &missing, &sessions); err != nil ||
		dirty != "[]" || missing != "[]" || sessions != "[]" {
		t.Fatalf("defaults = %q %q %q (%v)", dirty, missing, sessions, err)
	}
	for name, query := range map[string]string{
		"a second check of a report":  insert("c-9", "r1", "waiting", ""),
		"a second id":                 insert("c-1", "r9", "waiting", ""),
		"an unknown state":            insert("c-9", "r9", "done", ""),
		"an escalation without state": insert("c-9", "r9", "incomplete", "same_reason"),
		"escalated without a reason":  insert("c-9", "r9", "escalated", ""),
		"an unknown escalation":       insert("c-9", "r9", "escalated", "tired"),
		"an empty report":             insert("c-9", "", "waiting", ""),
		"a check of no execution": `INSERT INTO lado_completion_checks (id, task_id, execution_session_id, report_id, reported_at, mode, heads_json, conditions_json, state, created_at)
			VALUES ('c-9', 'task', 'missing', 'r9', CURRENT_TIMESTAMP, 'observe', '{}', '[]', 'waiting', CURRENT_TIMESTAMP)`,
		"mode off": `INSERT INTO lado_completion_checks (id, task_id, execution_session_id, report_id, reported_at, mode, heads_json, conditions_json, state, created_at)
			VALUES ('c-9', 'task', 'session', 'r9', CURRENT_TIMESTAMP, 'off', '{}', '[]', 'waiting', CURRENT_TIMESTAMP)`,
		"heads as a list": `INSERT INTO lado_completion_checks (id, task_id, execution_session_id, report_id, reported_at, mode, heads_json, conditions_json, state, created_at)
			VALUES ('c-9', 'task', 'session', 'r9', CURRENT_TIMESTAMP, 'observe', '[]', '[]', 'waiting', CURRENT_TIMESTAMP)`,
		"a part id of a single run": `UPDATE lado_completion_checks SET part_id = 'core' WHERE id = 'c-1'`,
		"an unknown result":         `UPDATE lado_completion_checks SET result = 'partial' WHERE id = 'c-1'`,
		"an unknown rating":         `UPDATE lado_completion_checks SET rating = 'maybe' WHERE id = 'c-1'`,
		"negative attempts":         `UPDATE lado_completion_checks SET judge_attempts = -1 WHERE id = 'c-1'`,
		"broken missing JSON":       `UPDATE lado_completion_checks SET missing_json = '[' WHERE id = 'c-1'`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	mustExec(t, db, `UPDATE lado_completion_checks SET role = 'part', part_id = 'core' WHERE id = 'c-1'`)

	// lado_stage_agents takes completion now, and keeps its other checks.
	stageAgentColumns := []string{"project_id", "stage", "harness", "model", "effort", "updated_at"}
	if got := tableColumns(t, db, "lado_stage_agents"); !slices.Equal(got, stageAgentColumns) {
		t.Fatalf("lado_stage_agents columns = %v", got)
	}
	for _, stage := range []string{"plan", "critic", "execution", "integration", "resolve", "completion"} {
		mustExec(t, db, `INSERT INTO lado_stage_agents (project_id, stage, harness, model, updated_at)
			VALUES ('', ?, 'claude-code', 'opus', CURRENT_TIMESTAMP)`, stage)
	}
	mustExec(t, db, `INSERT INTO lado_stage_agents (project_id, stage, harness, model, effort, updated_at)
		VALUES ('p', 'completion', 'codex', 'gpt-5', 'high', CURRENT_TIMESTAMP)`)
	for name, query := range map[string]string{
		"an unknown stage":          `INSERT INTO lado_stage_agents (project_id, stage, harness, model, updated_at) VALUES ('p', 'judge', 'codex', 'gpt-5', CURRENT_TIMESTAMP)`,
		"a second completion row":   `INSERT INTO lado_stage_agents (project_id, stage, harness, model, updated_at) VALUES ('p', 'completion', 'codex', 'gpt-5', CURRENT_TIMESTAMP)`,
		"an empty completion model": `INSERT INTO lado_stage_agents (project_id, stage, harness, model, updated_at) VALUES ('q', 'completion', 'codex', '', CURRENT_TIMESTAMP)`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}

	provider := ladoMigrationProvider(t, db)
	if _, err := provider.DownTo(ctx, version-1); err != nil {
		t.Fatalf("down to %d: %v", version-1, err)
	}
	for _, table := range []string{"lado_completion_checks", "lado_completion_settings"} {
		if tableExists(t, db, table) {
			t.Fatalf("%s survived the down migration", table)
		}
	}
	if got := tableColumns(t, db, "lado_stage_agents"); !slices.Equal(got, stageAgentColumns) {
		t.Fatalf("lado_stage_agents columns after the down migration = %v", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_stage_agents`); got != 5 {
		t.Fatalf("lado_stage_agents rows after the down migration = %d, want the 5 other stages", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_stage_agents WHERE stage = 'completion'`); got != 0 {
		t.Fatalf("completion rows after the down migration = %d", got)
	}
	if _, err := db.Exec(`INSERT INTO lado_stage_agents (project_id, stage, harness, model, updated_at)
		VALUES ('p', 'completion', 'codex', 'gpt-5', CURRENT_TIMESTAMP)`); err == nil {
		t.Fatal("the old stage check took completion")
	}
	if !tableExists(t, db, "lado_executions") {
		t.Fatal("the down migration dropped lado_executions")
	}

	if _, err := provider.UpTo(ctx, version); err != nil {
		t.Fatalf("up to %d again: %v", version, err)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_completion_checks`); got != 0 {
		t.Errorf("lado_completion_checks has %d rows after going up again, want none", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_completion_settings WHERE id = 1 AND mode = 'observe'`); got != 1 {
		t.Errorf("the settings row after going up again = %d rows, want 1", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_stage_agents`); got != 5 {
		t.Errorf("lado_stage_agents rows after going up again = %d, want 5", got)
	}
	mustExec(t, db, `INSERT INTO lado_stage_agents (project_id, stage, harness, model, updated_at)
		VALUES ('p', 'completion', 'codex', 'gpt-5', CURRENT_TIMESTAMP)`)
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up to the latest: %v", err)
	}
	if got, want := appliedVersion(t, db, ladoVersionTable), latestLadoMigration(t); got != want {
		t.Fatalf("%s = %d, want %d", ladoVersionTable, got, want)
	}
}
