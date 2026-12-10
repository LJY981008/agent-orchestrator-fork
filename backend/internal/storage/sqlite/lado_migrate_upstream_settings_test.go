//go:build !race

package sqlite

import (
	"context"
	"slices"
	"testing"
)

// The upstream sync settings table (issue #136). Not to be confused with
// lado_migrate_upstream_sync_test.go, the regression test of the first
// upstream merge (#130). The file keeps two top-level tests: the sqlite-race
// CI shards split this package's tests by measured time, and every migration
// test opens a whole database (knowledge note sqlite-race-shard-shift).

// ladoUpstreamSyncColumns are 0025's columns in order.
var ladoUpstreamSyncColumns = []string{
	"project_id", "remote", "remote_url", "branch", "check_enabled", "interval_days", "commit_threshold", "overlap_threshold",
	"sync_task_id", "sync_issue_ref", "last_check_at", "last_check_upstream_sha", "last_check_base_sha",
	"last_check_new_commits", "last_check_overlap_files", "last_check_outcome", "last_check_error", "updated_at",
}

// 0025 creates lado_upstream_sync with its defaults and checks, and without
// a trigger or a foreign key.
func TestLadoMigrate0025UpstreamSyncTable(t *testing.T) {
	db := openLadoDatabase(t, 1)
	if got, want := appliedVersion(t, db, ladoVersionTable), latestLadoMigration(t); got != want || got < 25 {
		t.Fatalf("%s = %d, want %d", ladoVersionTable, got, want)
	}
	if got := tableColumns(t, db, "lado_upstream_sync"); !slices.Equal(got, ladoUpstreamSyncColumns) {
		t.Fatalf("lado_upstream_sync columns = %v, want %v", got, ladoUpstreamSyncColumns)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM pragma_foreign_key_list('lado_upstream_sync')`); got != 0 {
		t.Errorf("lado_upstream_sync has %d foreign keys, want none", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND tbl_name = 'lado_upstream_sync'`); got != 0 {
		t.Errorf("lado_upstream_sync has %d triggers, want none", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_upstream_sync`); got != 0 {
		t.Errorf("lado_upstream_sync has %d rows after the migration, want none", got)
	}

	mustExec(t, db, `INSERT INTO lado_upstream_sync (project_id, updated_at) VALUES ('p', CURRENT_TIMESTAMP)`)
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_upstream_sync
		WHERE remote = '' AND remote_url = '' AND branch = 'main' AND check_enabled = 0 AND interval_days = 7
		  AND commit_threshold = 200 AND overlap_threshold = 0 AND sync_task_id = '' AND sync_issue_ref = ''
		  AND last_check_at IS NULL AND last_check_outcome = '' AND last_check_new_commits = 0`); got != 1 {
		t.Error("the defaults are not off, main, 7 days, 200 commits, no overlap threshold, no task and no check")
	}
	for _, set := range []string{"interval_days = 1", "interval_days = 30", "commit_threshold = 1", "commit_threshold = 100000",
		"overlap_threshold = 10000", "check_enabled = 1", "last_check_at = CURRENT_TIMESTAMP"} {
		mustExec(t, db, `UPDATE lado_upstream_sync SET `+set)
	}
	for _, outcome := range []string{"", "up_to_date", "notified", "issue_created", "open_task", "error"} {
		mustExec(t, db, `UPDATE lado_upstream_sync SET last_check_outcome = ?`, outcome)
	}
	for name, query := range map[string]string{
		"a second row of the project": `INSERT INTO lado_upstream_sync (project_id, updated_at) VALUES ('p', CURRENT_TIMESTAMP)`,
		"a null project":              `INSERT INTO lado_upstream_sync (project_id, updated_at) VALUES (NULL, CURRENT_TIMESTAMP)`,
		"an empty branch":             `UPDATE lado_upstream_sync SET branch = ''`,
		"another check_enabled":       `UPDATE lado_upstream_sync SET check_enabled = 2`,
		"zero days":                   `UPDATE lado_upstream_sync SET interval_days = 0`,
		"31 days":                     `UPDATE lado_upstream_sync SET interval_days = 31`,
		"zero commits":                `UPDATE lado_upstream_sync SET commit_threshold = 0`,
		"too many commits":            `UPDATE lado_upstream_sync SET commit_threshold = 100001`,
		"a negative overlap":          `UPDATE lado_upstream_sync SET overlap_threshold = -1`,
		"too many overlaps":           `UPDATE lado_upstream_sync SET overlap_threshold = 10001`,
		"negative new commits":        `UPDATE lado_upstream_sync SET last_check_new_commits = -1`,
		"negative overlap files":      `UPDATE lado_upstream_sync SET last_check_overlap_files = -1`,
		"another outcome":             `UPDATE lado_upstream_sync SET last_check_outcome = 'done'`,
		"a null task":                 `UPDATE lado_upstream_sync SET sync_task_id = NULL`,
		"no settings time":            `UPDATE lado_upstream_sync SET updated_at = NULL`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// Down from 0025 drops only its table and keeps the earlier rows (0022's
// chat retention, 0024's accepted snapshot); going up again brings it back
// empty.
func TestLadoMigrate0025StepsKeepEarlierRows(t *testing.T) {
	ctx := context.Background()
	db := openLadoDatabase(t, 1)
	insertLadoSnapshotFixture(t, db)
	mustExec(t, db, `UPDATE lado_plan_approvals SET accepted_issue_snapshot_sha256 = 'accepted' WHERE id = 'approval'`)
	mustExec(t, db, `INSERT INTO lado_chat_retention (id, enabled, updated_at) VALUES (1, 1, CURRENT_TIMESTAMP)`)
	mustExec(t, db, `INSERT INTO lado_upstream_sync (project_id, remote, remote_url, sync_task_id, updated_at)
		VALUES ('p', 'upstream', 'https://github.com/acme/up.git', 'task-1', CURRENT_TIMESTAMP)`)

	provider := ladoMigrationProvider(t, db)
	if _, err := provider.DownTo(ctx, 25); err != nil {
		t.Fatalf("down to 0025: %v", err)
	}
	if _, err := provider.Down(ctx); err != nil {
		t.Fatalf("down from 0025: %v", err)
	}
	if got := appliedVersion(t, db, ladoVersionTable); got != 24 {
		t.Fatalf("%s after the down migration = %d, want 24", ladoVersionTable, got)
	}
	if tableExists(t, db, "lado_upstream_sync") {
		t.Fatal("lado_upstream_sync survived the 0025 down migration")
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_chat_retention WHERE enabled = 1`); got != 1 {
		t.Fatalf("0022 settings after the down migration = %d, want 1", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_plan_approvals WHERE accepted_issue_snapshot_sha256 = 'accepted'`); got != 1 {
		t.Fatalf("0024 accepted snapshots after the down migration = %d, want 1", got)
	}

	if _, err := provider.UpByOne(ctx); err != nil {
		t.Fatalf("up to 0025: %v", err)
	}
	if got := appliedVersion(t, db, ladoVersionTable); got != 25 {
		t.Fatalf("%s after the up migration = %d, want 25", ladoVersionTable, got)
	}
	if got := tableColumns(t, db, "lado_upstream_sync"); !slices.Equal(got, ladoUpstreamSyncColumns) {
		t.Errorf("lado_upstream_sync columns after the round trip = %v, want %v", got, ladoUpstreamSyncColumns)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_upstream_sync`); got != 0 {
		t.Errorf("lado_upstream_sync after the round trip has %d rows, want 0", got)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up to the latest: %v", err)
	}
	if got, want := appliedVersion(t, db, ladoVersionTable), latestLadoMigration(t); got != want {
		t.Fatalf("%s = %d, want %d", ladoVersionTable, got, want)
	}
}
