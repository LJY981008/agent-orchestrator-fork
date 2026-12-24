package store_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"
)

// ladoSkillProposalTables are the tables 0044 adds.
var ladoSkillProposalTables = []string{"lado_skill_proposal_runs", "lado_skill_proposal_settings", "lado_skill_proposals"}

// 0044 applies on a database at 0043 without changing a row of the tables
// before it, adds the three skill proposal tables, and goes down and up again.
func TestLadoMigrateSkillProposals(t *testing.T) {
	ctx := context.Background()
	_, raw := openLadoQueueStore(t)
	provider := ladoSkillProvider(t, raw)
	if _, err := provider.DownTo(ctx, 43); err != nil {
		t.Fatalf("down to 0043: %v", err)
	}
	ladoSkillProposalTablesWant(t, raw, 0)
	// Rows of the tables before 0044, as a database at 0043 has them.
	for _, statement := range []string{
		`INSERT INTO lado_project_settings (project_id, lado_mode, updated_at) VALUES ('p', 1, CURRENT_TIMESTAMP)`,
		`INSERT INTO lado_skill_notes (project_id, task_id, session_id, kind, skill, wrong, created_at, updated_at)
			VALUES ('p', 't', 's', 'update', 'verify', 'the port is 3000', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
	} {
		if _, err := raw.ExecContext(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	before := ladoTableSnapshot(t, raw, ladoSkillProposalTables)
	if !strings.Contains(before, "the port is 3000") {
		t.Fatalf("the snapshot misses the rows written at 0043:\n%s", before)
	}
	// Up to 0044 only: 0045 adds a column to lado_skill_notes.
	if _, err := provider.UpTo(ctx, 44); err != nil {
		t.Fatalf("up from 0043: %v", err)
	}
	var version int64
	if err := raw.QueryRow(`SELECT max(version_id) FROM lado_goose_db_version WHERE is_applied`).Scan(&version); err != nil || version != 44 {
		t.Fatalf("LADO version after up = %d (%v), want 44", version, err)
	}
	if after := ladoTableSnapshot(t, raw, ladoSkillProposalTables); after != before {
		t.Fatalf("0044 changed existing rows:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	ladoSkillProposalTablesWant(t, raw, 1)
	for _, table := range ladoSkillProposalTables {
		var n int
		if err := raw.QueryRow(`SELECT count(*) FROM "` + table + `"`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s after up: %d rows (%v), want an empty table", table, n, err)
		}
	}
	// Down drops the tables and their indexes, and up makes them again.
	if _, err := provider.DownTo(ctx, 43); err != nil {
		t.Fatalf("down to 0043 again: %v", err)
	}
	ladoSkillProposalTablesWant(t, raw, 0)
	var indexes int
	if err := raw.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name LIKE 'lado_skill_proposal%'`).Scan(&indexes); err != nil || indexes != 0 {
		t.Fatalf("indexes at 0043 after down: %d (%v), want none", indexes, err)
	}
	if after := ladoTableSnapshot(t, raw, ladoSkillProposalTables); after != before {
		t.Fatalf("0044 down changed existing rows:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
	ladoSkillProposalTablesWant(t, raw, 1)
}

// ladoSkillProposalTablesWant fails unless each table 0044 adds exists want
// times (0 or 1).
func ladoSkillProposalTablesWant(t *testing.T, raw *sql.DB, want int) {
	t.Helper()
	for _, table := range ladoSkillProposalTables {
		var n int
		if err := raw.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&n); err != nil || n != want {
			t.Fatalf("%s: %d tables (%v), want %d", table, n, err, want)
		}
	}
}

// The skill proposal tables take only the values the domain has, hold a
// target once while it is pending only, and lose a deleted task.
func TestLadoMigrateSkillProposalChecks(t *testing.T) {
	ctx := context.Background()
	_, raw := openLadoQueueStore(t)
	const proposal = `INSERT INTO lado_skill_proposals (id, project_id, kind, state, target_key, skill, created_at, decided_at)
		VALUES (?, 'p', 'update', ?, 'update:verify', 'verify', CURRENT_TIMESTAMP, ?)`
	good := []struct {
		statement string
		args      []any
	}{
		{`INSERT INTO lado_skill_proposal_settings (project_id, updated_at) VALUES ('p', CURRENT_TIMESTAMP)`, nil},
		{proposal, []any{"sp-1", "pending", nil}},
		// A decided proposal does not hold its target: a new pending one can
		// take it.
		{proposal, []any{"sp-2", "rejected", "2026-12-01 00:00:00"}},
		{proposal, []any{"sp-3", "stale", "2026-12-01 00:00:00"}},
		{`INSERT INTO lado_skill_proposals (id, project_id, kind, state, target_key, skill, created_at) VALUES
			('sp-4', 'q', 'update', 'pending', 'update:verify', 'verify', CURRENT_TIMESTAMP)`, nil},
		{`INSERT INTO lado_skill_proposal_runs (id, project_id, run_trigger, state, started_at)
			VALUES ('run-1', 'p', 'schedule', 'running', CURRENT_TIMESTAMP)`, nil},
		{`INSERT INTO lado_tasks (id, project_id, issue_repo, agent, model, created_at, updated_at)
			VALUES ('task-1', 'p', 'github:acme/demo', 'claude-code', 'opus', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`, nil},
		{`UPDATE lado_skill_proposals SET filing_state = 'unconfirmed', task_id = 'task-1' WHERE id = 'sp-2'`, nil},
	}
	for _, g := range good {
		if _, err := raw.ExecContext(ctx, g.statement, g.args...); err != nil {
			t.Fatalf("%s: %v", g.statement, err)
		}
	}
	var enabled, window, minTasks, minReports, minNotes, maxProposals, interval, runs, kib int
	if err := raw.QueryRow(`SELECT enabled, window_days, min_tasks, min_reports, min_notes, max_proposals,
		interval_hours, max_runs_per_day, max_input_kib FROM lado_skill_proposal_settings`).Scan(
		&enabled, &window, &minTasks, &minReports, &minNotes, &maxProposals, &interval, &runs, &kib); err != nil {
		t.Fatalf("read default settings: %v", err)
	}
	if enabled != 0 || window != 90 || minTasks != 4 || minReports != 3 || minNotes != 3 || maxProposals != 2 ||
		interval != 24 || runs != 2 || kib != 64 {
		t.Fatalf("default settings = %d %d %d %d %d %d %d %d %d, want off and the domain's defaults",
			enabled, window, minTasks, minReports, minNotes, maxProposals, interval, runs, kib)
	}
	var outline, filing string
	var task sql.NullString
	if err := raw.QueryRow(`SELECT outline_json, filing_state, task_id FROM lado_skill_proposals WHERE id = 'sp-1'`).Scan(&outline, &filing, &task); err != nil ||
		outline != "[]" || filing != "" || task.Valid {
		t.Fatalf("default proposal = outline %q filing %q task %v (%v)", outline, filing, task, err)
	}
	// Deleting the task leaves the proposal without one.
	if _, err := raw.ExecContext(ctx, `DELETE FROM lado_tasks WHERE id = 'task-1'`); err != nil {
		t.Fatalf("delete task: %v", err)
	}
	if err := raw.QueryRow(`SELECT task_id FROM lado_skill_proposals WHERE id = 'sp-2'`).Scan(&task); err != nil || task.Valid {
		t.Fatalf("task after delete = %v (%v), want NULL", task, err)
	}
	for name, statement := range map[string]string{
		"a second pending target":        `INSERT INTO lado_skill_proposals (id, project_id, kind, state, target_key, skill, created_at) VALUES ('sp-9', 'p', 'update', 'pending', 'update:verify', 'verify', CURRENT_TIMESTAMP)`,
		"a decided proposal moving back": `UPDATE lado_skill_proposals SET state = 'pending', decided_at = NULL WHERE id = 'sp-3'`,
		"an unknown kind":                `UPDATE lado_skill_proposals SET kind = 'delete' WHERE id = 'sp-1'`,
		"an unknown state":               `UPDATE lado_skill_proposals SET state = 'closed' WHERE id = 'sp-1'`,
		"an unknown filing state":        `UPDATE lado_skill_proposals SET filing_state = 'lost' WHERE id = 'sp-2'`,
		"a pending proposal filing":      `UPDATE lado_skill_proposals SET filing_state = 'filing' WHERE id = 'sp-1'`,
		"a pending proposal decided":     `UPDATE lado_skill_proposals SET decided_at = CURRENT_TIMESTAMP WHERE id = 'sp-1'`,
		"a decided proposal undecided":   `UPDATE lado_skill_proposals SET decided_at = NULL WHERE id = 'sp-2'`,
		"an outline that is an object":   `UPDATE lado_skill_proposals SET outline_json = '{}' WHERE id = 'sp-1'`,
		"signals that are not JSON":      `UPDATE lado_skill_proposals SET signals_json = '[' WHERE id = 'sp-1'`,
		"negative plan attempts":         `UPDATE lado_skill_proposals SET plan_attempts = -1 WHERE id = 'sp-1'`,
		"a task that does not exist":     `UPDATE lado_skill_proposals SET task_id = 'task-9' WHERE id = 'sp-2'`,
		"an empty project":               `INSERT INTO lado_skill_proposals (id, project_id, kind, state, target_key, skill, created_at) VALUES ('sp-8', '', 'create', 'pending', 'create:a/b', 'ab', CURRENT_TIMESTAMP)`,
		"an empty target":                `INSERT INTO lado_skill_proposals (id, project_id, kind, state, target_key, skill, created_at) VALUES ('sp-8', 'p', 'create', 'pending', '', 'ab', CURRENT_TIMESTAMP)`,
		"an empty skill":                 `INSERT INTO lado_skill_proposals (id, project_id, kind, state, target_key, skill, created_at) VALUES ('sp-8', 'p', 'create', 'pending', 'create:a/b', '', CURRENT_TIMESTAMP)`,
		"settings off range":             `UPDATE lado_skill_proposal_settings SET window_days = 29`,
		"settings enabled 2":             `UPDATE lado_skill_proposal_settings SET enabled = 2`,
		"settings of no project":         `INSERT INTO lado_skill_proposal_settings (project_id, updated_at) VALUES ('', CURRENT_TIMESTAMP)`,
		"an unknown trigger":             `UPDATE lado_skill_proposal_runs SET run_trigger = 'merge'`,
		"an unknown run state":           `UPDATE lado_skill_proposal_runs SET state = 'stopped'`,
		"a running run finished":         `UPDATE lado_skill_proposal_runs SET finished_at = CURRENT_TIMESTAMP`,
		"a finished run without a time":  `UPDATE lado_skill_proposal_runs SET state = 'done'`,
		"a short hash":                   `UPDATE lado_skill_proposal_runs SET signals_sha256 = 'abc'`,
		"truncated 2":                    `UPDATE lado_skill_proposal_runs SET truncated = 2`,
		"negative calls":                 `UPDATE lado_skill_proposal_runs SET calls = -1`,
	} {
		if _, err := raw.ExecContext(ctx, statement); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
