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

// ladoPartReviewColumns are lado_part_reviews' columns in order.
var ladoPartReviewColumns = []string{
	"id", "queue_entry_id", "task_id", "part_id", "round", "attempt", "state",
	"part_session_id", "ranges_json", "reviewer_session_id", "spawn_request", "spawn_expires_at",
	"harness", "model", "effort", "findings", "error_message",
	"part_done_at", "started_at", "submitted_at", "fix_requested_at", "updated_at",
}

// The part reviews migration (#106) rebuilds lado_stage_agents with the two
// new stages and keeps its rows, creates lado_part_reviews with its keys,
// checks and spawn request index, and adds verdict_seen_at to
// lado_execution_reviews. Its down migration drops the new stages' rows,
// rebuilds the six-stage table of 0034 with the old rows, drops
// lado_part_reviews and verdict_seen_at; going up again works. The same
// test then takes the gardener stage migration (#188) up and down over rows
// of every stage before it.
func TestLadoMigratePartReviews(t *testing.T) {
	ctx := context.Background()
	version := ladoMigrationVersion(t, "lado_part_reviews")
	db := openLadoDatabase(t, 1)
	if got := appliedVersion(t, db, ladoVersionTable); got < version {
		t.Fatalf("%s = %d, want at least %d", ladoVersionTable, got, version)
	}
	if got := tableColumns(t, db, "lado_stage_agents"); !slices.Equal(got, ladoStageAgentColumns) {
		t.Fatalf("lado_stage_agents columns = %v, want %v", got, ladoStageAgentColumns)
	}
	if got := tableColumns(t, db, "lado_part_reviews"); !slices.Equal(got, ladoPartReviewColumns) {
		t.Fatalf("lado_part_reviews columns = %v", got)
	}
	if got := tableColumns(t, db, "lado_execution_reviews"); len(got) == 0 || got[len(got)-1] != "verdict_seen_at" {
		t.Fatalf("lado_execution_reviews columns = %v, want them to end with verdict_seen_at", got)
	}
	for _, table := range []string{"lado_stage_agents", "lado_part_reviews"} {
		if got := countRows(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND tbl_name = '`+table+`'`); got != 0 {
			t.Errorf("%s has %d triggers, want none", table, got)
		}
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM pragma_foreign_key_list('lado_stage_agents')`); got != 0 {
		t.Errorf("lado_stage_agents has %d foreign keys, want none", got)
	}
	// Foreign keys stay among LADO tables (TDD section 4.2).
	if got := countRows(t, db, `SELECT COUNT(*) FROM pragma_foreign_key_list('lado_part_reviews') WHERE substr("table", 1, 5) <> 'lado_'`); got != 0 {
		t.Errorf("lado_part_reviews has %d foreign keys to upstream tables, want none", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM pragma_foreign_key_list('lado_part_reviews') WHERE "table" = 'lado_task_parts'`); got != 2 {
		t.Errorf("lado_part_reviews refers to lado_task_parts with %d columns, want 2", got)
	}
	if got := ladoIndexColumns(t, db, "lado_part_reviews_by_spawn_request"); !slices.Equal(got, []string{"spawn_request"}) {
		t.Errorf("lado_part_reviews_by_spawn_request columns = %v", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM pragma_index_list('lado_part_reviews')
		WHERE name = 'lado_part_reviews_by_spawn_request' AND "unique" = 1 AND partial = 1`); got != 1 {
		t.Error("lado_part_reviews_by_spawn_request is not a partial unique index")
	}

	// Build lado_stage_agents as the migration before left it, with a row of
	// every stage it knows.
	provider := ladoMigrationProvider(t, db)
	if _, err := provider.DownTo(ctx, version-1); err != nil {
		t.Fatalf("down to %d: %v", version-1, err)
	}
	oldStages := []string{"plan", "critic", "execution", "integration", "resolve", "completion"}
	for _, stage := range oldStages {
		mustExec(t, db, `INSERT INTO lado_stage_agents (project_id, stage, harness, model, effort, updated_at)
			VALUES ('p', ?, 'claude-code', 'opus-'||?, 'high', '2026-12-15 09:00:00+00:00')`, stage, stage)
	}
	if _, err := db.Exec(`INSERT INTO lado_stage_agents (project_id, stage, harness, model, updated_at)
		VALUES ('p', 'part_review', 'claude-code', 'sonnet', CURRENT_TIMESTAMP)`); err == nil {
		t.Fatal("the six-stage table accepted part_review")
	}
	type stageRow struct{ project, stage, harness, model, effort, updated string }
	stageRows := func() []stageRow {
		t.Helper()
		rows, err := db.Query(`SELECT project_id, stage, harness, model, effort, CAST(updated_at AS TEXT)
			FROM lado_stage_agents ORDER BY project_id, stage`)
		if err != nil {
			t.Fatalf("read stage agents: %v", err)
		}
		defer rows.Close()
		var got []stageRow
		for rows.Next() {
			var r stageRow
			if err := rows.Scan(&r.project, &r.stage, &r.harness, &r.model, &r.effort, &r.updated); err != nil {
				t.Fatalf("scan stage agent: %v", err)
			}
			got = append(got, r)
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("read stage agents: %v", err)
		}
		return got
	}
	before := stageRows()
	if len(before) != len(oldStages) {
		t.Fatalf("stage rows before = %+v", before)
	}

	if _, err := provider.UpTo(ctx, version); err != nil {
		t.Fatalf("up to %d: %v", version, err)
	}
	if after := stageRows(); !slices.Equal(after, before) {
		t.Fatalf("stage rows after the migration = %+v\nwant %+v", after, before)
	}
	for _, stage := range []string{"part_review", "boundary_review"} {
		mustExec(t, db, `INSERT INTO lado_stage_agents (project_id, stage, harness, model, updated_at)
			VALUES ('p', ?, 'claude-code', 'sonnet', CURRENT_TIMESTAMP)`, stage)
		mustExec(t, db, `INSERT INTO lado_stage_agents (project_id, stage, harness, model, updated_at)
			VALUES ('', ?, 'codex', 'gpt-5', CURRENT_TIMESTAMP)`, stage)
	}
	for name, query := range map[string]string{
		"an unknown stage":      `INSERT INTO lado_stage_agents (project_id, stage, harness, model, updated_at) VALUES ('p', 'review', 'codex', 'gpt-5', CURRENT_TIMESTAMP)`,
		"a second part review":  `INSERT INTO lado_stage_agents (project_id, stage, harness, model, updated_at) VALUES ('p', 'part_review', 'codex', 'gpt-5', CURRENT_TIMESTAMP)`,
		"an empty model":        `INSERT INTO lado_stage_agents (project_id, stage, harness, model, updated_at) VALUES ('q', 'boundary_review', 'codex', '', CURRENT_TIMESTAMP)`,
		"an empty harness":      `INSERT INTO lado_stage_agents (project_id, stage, harness, model, updated_at) VALUES ('q', 'boundary_review', '', 'gpt-5', CURRENT_TIMESTAMP)`,
		"a null project":        `INSERT INTO lado_stage_agents (project_id, stage, harness, model, updated_at) VALUES (NULL, 'part_review', 'codex', 'gpt-5', CURRENT_TIMESTAMP)`,
		"a stage set to review": `UPDATE lado_stage_agents SET stage = 'review' WHERE project_id = 'p' AND stage = 'part_review'`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}

	insertLadoExecutionFixture(t, db)
	insertLadoPartRunFixture(t, db)
	review := func(id, part string, round, attempt int, state, spawn, reviewer string) string {
		return `INSERT INTO lado_part_reviews (id, queue_entry_id, task_id, part_id, round, attempt, state, spawn_request, spawn_expires_at, reviewer_session_id, part_done_at, updated_at)
			VALUES ('` + id + `', 'entry', 'task', '` + part + `', ` + strconv.Itoa(round) + `, ` + strconv.Itoa(attempt) + `, '` + state + `', '` + spawn + `',
			CURRENT_TIMESTAMP, '` + reviewer + `', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`
	}
	mustExec(t, db, review("r-1", "a", 1, 1, "starting", "lado:part-review/r-1", ""))
	mustExec(t, db, review("r-2", "a", 1, 2, "running", "", "reviewer"))
	mustExec(t, db, review("r-3", "a", 2, 1, "approved", "", "reviewer"))
	mustExec(t, db, review("r-4", "a", 2, 2, "cancelled", "", ""))
	var ranges string
	if err := db.QueryRow(`SELECT ranges_json FROM lado_part_reviews WHERE id = 'r-1'`).Scan(&ranges); err != nil || ranges != "[]" {
		t.Fatalf("default ranges = %q, %v; want []", ranges, err)
	}
	for name, query := range map[string]string{
		"a second round and attempt": review("r-5", "a", 1, 1, "failed", "", ""),
		"a second spawn request":     review("r-6", "a", 3, 1, "starting", "lado:part-review/r-1", ""),
		"a part the run lacks":       review("r-7", "z", 1, 1, "failed", "", ""),
		"an unknown state":           review("r-8", "a", 3, 1, "done", "", ""),
		"round 0":                    review("r-9", "a", 0, 1, "failed", "", ""),
		"attempt 0":                  review("r-10", "a", 3, 0, "failed", "", ""),
		"an empty id":                review("", "a", 3, 1, "failed", "", ""),
		"a settled spawn request":    review("r-11", "a", 3, 1, "approved", "lado:part-review/r-11", "reviewer"),
		"running without reviewer":   review("r-12", "a", 3, 1, "running", "", ""),
		"invalid ranges":             `UPDATE lado_part_reviews SET ranges_json = '{' WHERE id = 'r-1'`,
		"no done time":               `UPDATE lado_part_reviews SET part_done_at = NULL WHERE id = 'r-1'`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	mustExec(t, db, `INSERT INTO lado_execution_reviews (review_run_id, execution_session_id, head_sha, round, created_at, verdict_seen_at)
		VALUES ('review-run', 'session', 'h', 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)

	// The down migration succeeds with rows of the new stages and keeps the
	// old ones as they were.
	if _, err := provider.DownTo(ctx, version-1); err != nil {
		t.Fatalf("down to %d with rows of the new stages: %v", version-1, err)
	}
	if after := stageRows(); !slices.Equal(after, before) {
		t.Fatalf("stage rows after the down migration = %+v\nwant %+v", after, before)
	}
	if got := tableColumns(t, db, "lado_stage_agents"); !slices.Equal(got, ladoStageAgentColumns) {
		t.Fatalf("lado_stage_agents columns after the down migration = %v", got)
	}
	if _, err := db.Exec(`INSERT INTO lado_stage_agents (project_id, stage, harness, model, updated_at)
		VALUES ('q', 'boundary_review', 'claude-code', 'sonnet', CURRENT_TIMESTAMP)`); err == nil {
		t.Fatal("the table after the down migration accepted boundary_review")
	}
	if tableExists(t, db, "lado_part_reviews") {
		t.Fatal("lado_part_reviews survived the down migration")
	}
	if got := tableColumns(t, db, "lado_execution_reviews"); slices.Contains(got, "verdict_seen_at") {
		t.Fatal("lado_execution_reviews.verdict_seen_at survived the down migration")
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_execution_reviews WHERE review_run_id = 'review-run'`); got != 1 {
		t.Fatalf("execution reviews after the down migration = %d, want 1", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_task_parts WHERE queue_entry_id = 'entry'`); got != 1 {
		t.Fatalf("task parts after the down migration = %d, want 1", got)
	}

	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up to the latest again: %v", err)
	}
	if got, want := appliedVersion(t, db, ladoVersionTable), latestLadoMigration(t); got != want {
		t.Fatalf("%s = %d, want %d", ladoVersionTable, got, want)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_part_reviews`); got != 0 {
		t.Errorf("lado_part_reviews has %d rows after going up again, want none", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_execution_reviews WHERE verdict_seen_at IS NULL`); got != 1 {
		t.Errorf("execution reviews without a seen verdict after going up again = %d, want 1", got)
	}
	mustExec(t, db, review("r-1", "a", 1, 1, "starting", "lado:part-review/r-1", ""))

	// The gardener stage migration (#188) rebuilds the table of 0035 with
	// the stage garden. It keeps the rows of the stages before it, the new
	// stages of 0035 among them; its down migration drops only the garden
	// rows and brings back the eight-stage check.
	garden := ladoMigrationVersion(t, "lado_garden_stage")
	if garden <= version {
		t.Fatalf("garden stage migration %d comes before %d", garden, version)
	}
	if _, err := provider.DownTo(ctx, garden-1); err != nil {
		t.Fatalf("down to %d: %v", garden-1, err)
	}
	for _, stage := range []string{"part_review", "boundary_review"} {
		mustExec(t, db, `INSERT INTO lado_stage_agents (project_id, stage, harness, model, effort, updated_at)
			VALUES ('p', ?, 'claude-code', 'opus-'||?, 'high', '2026-12-15 09:00:00+00:00')`, stage, stage)
	}
	if _, err := db.Exec(`INSERT INTO lado_stage_agents (project_id, stage, harness, model, updated_at)
		VALUES ('p', 'garden', 'claude-code', 'sonnet', CURRENT_TIMESTAMP)`); err == nil {
		t.Fatal("the eight-stage table accepted garden")
	}
	eight := stageRows()
	if len(eight) != len(oldStages)+2 {
		t.Fatalf("stage rows before the garden migration = %+v", eight)
	}
	if _, err := provider.UpTo(ctx, garden); err != nil {
		t.Fatalf("up to %d: %v", garden, err)
	}
	if after := stageRows(); !slices.Equal(after, eight) {
		t.Fatalf("stage rows after the garden migration = %+v\nwant %+v", after, eight)
	}
	if got := tableColumns(t, db, "lado_stage_agents"); !slices.Equal(got, ladoStageAgentColumns) {
		t.Fatalf("lado_stage_agents columns after the garden migration = %v", got)
	}
	mustExec(t, db, `INSERT INTO lado_stage_agents (project_id, stage, harness, model, updated_at)
		VALUES ('p', 'garden', 'claude-code', 'sonnet', CURRENT_TIMESTAMP)`)
	mustExec(t, db, `INSERT INTO lado_stage_agents (project_id, stage, harness, model, updated_at)
		VALUES ('', 'garden', 'codex', 'gpt-5', CURRENT_TIMESTAMP)`)
	for name, query := range map[string]string{
		"a second garden":  `INSERT INTO lado_stage_agents (project_id, stage, harness, model, updated_at) VALUES ('p', 'garden', 'codex', 'gpt-5', CURRENT_TIMESTAMP)`,
		"an unknown stage": `INSERT INTO lado_stage_agents (project_id, stage, harness, model, updated_at) VALUES ('p', 'gardener', 'codex', 'gpt-5', CURRENT_TIMESTAMP)`,
		"an empty model":   `INSERT INTO lado_stage_agents (project_id, stage, harness, model, updated_at) VALUES ('q', 'garden', 'codex', '', CURRENT_TIMESTAMP)`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := provider.DownTo(ctx, garden-1); err != nil {
		t.Fatalf("down to %d with garden rows: %v", garden-1, err)
	}
	if after := stageRows(); !slices.Equal(after, eight) {
		t.Fatalf("stage rows after the garden down migration = %+v\nwant %+v", after, eight)
	}
	if _, err := db.Exec(`INSERT INTO lado_stage_agents (project_id, stage, harness, model, updated_at)
		VALUES ('q', 'garden', 'claude-code', 'sonnet', CURRENT_TIMESTAMP)`); err == nil {
		t.Fatal("the table after the garden down migration accepted garden")
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up to the latest after the garden down migration: %v", err)
	}
	if after := stageRows(); !slices.Equal(after, eight) {
		t.Fatalf("stage rows after going up again = %+v\nwant %+v", after, eight)
	}
}
