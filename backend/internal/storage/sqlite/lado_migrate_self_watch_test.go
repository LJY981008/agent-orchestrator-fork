//go:build !race

package sqlite

import (
	"context"
	"database/sql"
	"slices"
	"testing"
)

// The test file keeps one top-level test: the sqlite-race CI shards split
// this package's tests by measured time, and every migration test opens a
// whole database (knowledge note sqlite-race-shard-shift).

// The self-watch migration (#170) creates lado_self_watch_settings, with one
// enabled row at most, and lado_self_incidents, whose tasks are let go with
// SET NULL, with their checks and no change trigger. Its down migration drops
// both; going up again brings them back empty.
func TestLadoMigrateSelfWatch(t *testing.T) {
	ctx := context.Background()
	version := ladoMigrationVersion(t, "lado_self_watch")
	db := openLadoDatabase(t, 1)
	if got := appliedVersion(t, db, ladoVersionTable); got < version {
		t.Fatalf("%s = %d, want at least %d", ladoVersionTable, got, version)
	}
	for table, columns := range map[string][]string{
		"lado_self_watch_settings": {"project_id", "enabled", "sources_json", "repository", "error_min_count",
			"warn_min_count", "daily_issue_cap", "auto_plan", "auto_plan_daily_cap", "analysis_daily_cap",
			"analysis_timeout_minutes", "redact_terms_json", "cursors_json", "updated_at"},
		"lado_self_incidents": {"id", "project_id", "fingerprint", "source", "level", "kind", "location", "samples_json",
			"count", "cycle_count", "first_seen_at", "last_seen_at", "cycle_started_at", "sessions_json", "tasks_json",
			"state", "held", "held_at", "analysis_attempts", "analysis_session_id", "analysis_started_at",
			"analysis_finished_at", "duplicate_candidates_json", "analysis", "duplicate_of", "upstream_candidate",
			"analysis_failure", "task_id", "issue_ref", "previous_issue_ref", "linked_task_id", "issue_created_at",
			"auto_plan_requested_at", "auto_plan_held", "ignored", "ignored_at", "created_at", "updated_at"},
	} {
		if got := tableColumns(t, db, table); !slices.Equal(got, columns) {
			t.Errorf("%s columns = %v, want %v", table, got, columns)
		}
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM pragma_index_list('lado_self_watch_settings')
		WHERE name = 'lado_self_watch_settings_one_enabled' AND "unique" = 1 AND partial = 1`); got != 1 {
		t.Error("lado_self_watch_settings_one_enabled is not a partial unique index")
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM pragma_foreign_key_list('lado_self_incidents')
		WHERE "table" = 'lado_tasks' AND on_delete = 'SET NULL' AND "from" IN ('task_id', 'linked_task_id')`); got != 2 {
		t.Errorf("lado_self_incidents has %d SET NULL task keys, want 2", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger'
		AND tbl_name IN ('lado_self_watch_settings', 'lado_self_incidents')`); got != 0 {
		t.Errorf("the self-watch tables have %d triggers, want none", got)
	}

	mustExec(t, db, `INSERT INTO lado_tasks (id, project_id, issue_repo, created_at, updated_at)
		VALUES ('task', 'p', 'github:o/r', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)
	mustExec(t, db, `INSERT INTO lado_tasks (id, project_id, issue_repo, created_at, updated_at)
		VALUES ('linked', 'p', 'github:o/r', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)
	mustExec(t, db, `INSERT INTO lado_self_watch_settings (project_id, enabled, updated_at) VALUES ('p', 1, CURRENT_TIMESTAMP)`)
	mustExec(t, db, `INSERT INTO lado_self_watch_settings (project_id, updated_at) VALUES ('q', CURRENT_TIMESTAMP)`)
	var sources, terms, cursors string
	if err := db.QueryRow(`SELECT sources_json, redact_terms_json, cursors_json FROM lado_self_watch_settings
		WHERE project_id = 'q'`).Scan(&sources, &terms, &cursors); err != nil || sources != "[]" || terms != "[]" || cursors != "{}" {
		t.Fatalf("default lists = %q %q %q, %v; want [] [] {}", sources, terms, cursors, err)
	}
	insertIncident := func(project, fingerprint string) string {
		return `INSERT INTO lado_self_incidents (project_id, fingerprint, source, level, first_seen_at, last_seen_at,
			cycle_started_at, created_at, updated_at)
			VALUES ('` + project + `', '` + fingerprint + `', 'daemon_log', 'error', CURRENT_TIMESTAMP,
			CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`
	}
	mustExec(t, db, insertIncident("p", "fp"))
	mustExec(t, db, `UPDATE lado_self_incidents SET task_id = 'task', linked_task_id = 'linked', state = 'filed',
		duplicate_candidates_json = '["github:o/r#2"]' WHERE fingerprint = 'fp'`)
	// The same fingerprint in another project is another incident.
	mustExec(t, db, insertIncident("q", "fp"))

	for name, query := range map[string]string{
		"a second enabled project":    `UPDATE lado_self_watch_settings SET enabled = 1 WHERE project_id = 'q'`,
		"an enabled value of 2":       `UPDATE lado_self_watch_settings SET enabled = 2 WHERE project_id = 'q'`,
		"an empty project":            `INSERT INTO lado_self_watch_settings (project_id, updated_at) VALUES ('', CURRENT_TIMESTAMP)`,
		"sources that are no array":   `UPDATE lado_self_watch_settings SET sources_json = '{}' WHERE project_id = 'q'`,
		"redact terms not JSON":       `UPDATE lado_self_watch_settings SET redact_terms_json = 'x' WHERE project_id = 'q'`,
		"cursors that are no object":  `UPDATE lado_self_watch_settings SET cursors_json = '[]' WHERE project_id = 'q'`,
		"an error minimum of 0":       `UPDATE lado_self_watch_settings SET error_min_count = 0 WHERE project_id = 'q'`,
		"a warn minimum over 10000":   `UPDATE lado_self_watch_settings SET warn_min_count = 10001 WHERE project_id = 'q'`,
		"an issue cap of 21":          `UPDATE lado_self_watch_settings SET daily_issue_cap = 21 WHERE project_id = 'q'`,
		"a plan cap of 0":             `UPDATE lado_self_watch_settings SET auto_plan_daily_cap = 0 WHERE project_id = 'q'`,
		"an analysis cap of 21":       `UPDATE lado_self_watch_settings SET analysis_daily_cap = 21 WHERE project_id = 'q'`,
		"a timeout of 4 minutes":      `UPDATE lado_self_watch_settings SET analysis_timeout_minutes = 4 WHERE project_id = 'q'`,
		"a second fingerprint":        insertIncident("p", "fp"),
		"an empty fingerprint":        insertIncident("p", ""),
		"an unknown source":           `UPDATE lado_self_incidents SET source = 'syslog'`,
		"an unknown level":            `UPDATE lado_self_incidents SET level = 'info'`,
		"an unknown state":            `UPDATE lado_self_incidents SET state = 'closed'`,
		"an unknown hold":             `UPDATE lado_self_incidents SET held = 'busy'`,
		"an unknown plan hold":        `UPDATE lado_self_incidents SET auto_plan_held = 'maybe'`,
		"a negative count":            `UPDATE lado_self_incidents SET count = -1`,
		"a negative cycle count":      `UPDATE lado_self_incidents SET cycle_count = -1`,
		"a negative attempt count":    `UPDATE lado_self_incidents SET analysis_attempts = -1`,
		"samples that are no array":   `UPDATE lado_self_incidents SET samples_json = '"x"'`,
		"candidates that are no list": `UPDATE lado_self_incidents SET duplicate_candidates_json = '{}'`,
		"an upstream flag of 2":       `UPDATE lado_self_incidents SET upstream_candidate = 2`,
		"an incident of no task":      `UPDATE lado_self_incidents SET task_id = 'nope'`,
		"a link to no task":           `UPDATE lado_self_incidents SET linked_task_id = 'nope'`,
		"no first seen time":          `UPDATE lado_self_incidents SET first_seen_at = NULL`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	// Turning the one enabled project off lets another turn on.
	mustExec(t, db, `UPDATE lado_self_watch_settings SET enabled = 0 WHERE project_id = 'p'`)
	mustExec(t, db, `UPDATE lado_self_watch_settings SET enabled = 1 WHERE project_id = 'q'`)

	mustExec(t, db, `DELETE FROM lado_tasks WHERE id IN ('task', 'linked')`)
	var task, linked sql.NullString
	var candidates string
	if err := db.QueryRow(`SELECT task_id, linked_task_id, duplicate_candidates_json FROM lado_self_incidents
		WHERE project_id = 'p'`).Scan(&task, &linked, &candidates); err != nil || task.Valid || linked.Valid ||
		candidates != `["github:o/r#2"]` {
		t.Fatalf("incident after its tasks went = %v %v %q, %v; want NULL NULL and the candidates", task, linked, candidates, err)
	}

	provider := ladoMigrationProvider(t, db)
	if _, err := provider.DownTo(ctx, version-1); err != nil {
		t.Fatalf("down to %d: %v", version-1, err)
	}
	for _, table := range []string{"lado_self_watch_settings", "lado_self_incidents"} {
		if tableExists(t, db, table) {
			t.Fatalf("%s survived the down migration", table)
		}
	}
	if !tableExists(t, db, "lado_tasks") {
		t.Fatal("the down migration dropped lado_tasks")
	}
	if _, err := provider.UpTo(ctx, version); err != nil {
		t.Fatalf("up to %d again: %v", version, err)
	}
	if got := countRows(t, db, `SELECT (SELECT COUNT(*) FROM lado_self_watch_settings) + (SELECT COUNT(*) FROM lado_self_incidents)`); got != 0 {
		t.Errorf("the self-watch tables have %d rows after going up again, want none", got)
	}
	mustExec(t, db, insertIncident("p", "fp"))
}
