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

// The approval bundle migration (#141) creates lado_approval_bundles with its
// state checks, lado_approval_bundle_items and lado_plan_approval_waits with
// foreign keys only to LADO's own tables, and no change trigger. Its down
// migration drops those three tables and keeps the earlier ones; going up
// again brings them back empty.
func TestLadoMigrateApprovalBundles(t *testing.T) {
	ctx := context.Background()
	version := ladoMigrationVersion(t, "lado_approval_bundles")
	db := openLadoDatabase(t, 1)
	if got := appliedVersion(t, db, ladoVersionTable); got < version {
		t.Fatalf("%s = %d, want at least %d", ladoVersionTable, got, version)
	}
	for table, want := range map[string][]string{
		"lado_approval_bundles": {"id", "project_id", "orchestrator_session_id", "note", "after_task_ids", "state", "superseded_by",
			"created_at", "decided_at", "proof_nonce"},
		"lado_approval_bundle_items": {"bundle_id", "position", "task_id", "revision_id", "revision_sha256", "stage", "approval_id"},
		"lado_plan_approval_waits":   {"approval_id", "wait_task_id", "position"},
	} {
		if got := tableColumns(t, db, table); !slices.Equal(got, want) {
			t.Errorf("%s columns = %v, want %v", table, got, want)
		}
		if got := countRows(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND tbl_name = '`+table+`'`); got != 0 {
			t.Errorf("%s has %d triggers, want none", table, got)
		}
	}
	if got := ladoIndexColumns(t, db, "lado_approval_bundles_session"); !slices.Equal(got, []string{"orchestrator_session_id", "state", "created_at"}) {
		t.Errorf("session index columns = %v", got)
	}
	if got := ladoIndexColumns(t, db, "lado_plan_approval_waits_task"); !slices.Equal(got, []string{"wait_task_id"}) {
		t.Errorf("waits index columns = %v", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM pragma_foreign_key_list('lado_approval_bundles')`); got != 0 {
		t.Errorf("lado_approval_bundles has %d foreign keys, want none", got)
	}
	for table, want := range map[string]int{"lado_approval_bundle_items": 4, "lado_plan_approval_waits": 2} {
		if got := countRows(t, db, `SELECT COUNT(*) FROM pragma_foreign_key_list('`+table+`') WHERE "table" LIKE 'lado_%'`); got != want {
			t.Errorf("%s has %d foreign keys to LADO tables, want %d", table, got, want)
		}
	}

	insert := func(id, state, supersededBy, decided, nonce string) string {
		return `INSERT INTO lado_approval_bundles (id, project_id, orchestrator_session_id, state, superseded_by, created_at, decided_at, proof_nonce)
			VALUES ('` + id + `', 'p', 's', '` + state + `', '` + supersededBy + `', CURRENT_TIMESTAMP, ` + decided + `, '` + nonce + `')`
	}
	mustExec(t, db, insert("b-1", "proposed", "", "NULL", ""))
	mustExec(t, db, insert("b-2", "superseded", "b-3", "CURRENT_TIMESTAMP", ""))
	mustExec(t, db, insert("b-3", "approved", "", "CURRENT_TIMESTAMP", "nonce"))
	mustExec(t, db, insert("b-4", "dismissed", "", "CURRENT_TIMESTAMP", ""))
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_approval_bundles WHERE id = 'b-1' AND note = '' AND after_task_ids = '[]'`); got != 1 {
		t.Error("the defaults are not an empty note and no after tasks")
	}
	for name, query := range map[string]string{
		"a second id":                insert("b-1", "proposed", "", "NULL", ""),
		"another state":              insert("b-5", "expired", "", "CURRENT_TIMESTAMP", ""),
		"a decided proposal":         insert("b-6", "proposed", "", "CURRENT_TIMESTAMP", ""),
		"an undecided approval":      insert("b-7", "approved", "", "NULL", "nonce"),
		"superseded by nothing":      insert("b-8", "superseded", "", "CURRENT_TIMESTAMP", ""),
		"approved without a nonce":   insert("b-9", "approved", "", "CURRENT_TIMESTAMP", ""),
		"a nonce without approving":  insert("b-10", "dismissed", "", "CURRENT_TIMESTAMP", "nonce"),
		"an empty project":           `UPDATE lado_approval_bundles SET project_id = '' WHERE id = 'b-1'`,
		"after that is not an array": `UPDATE lado_approval_bundles SET after_task_ids = '{}' WHERE id = 'b-1'`,
		"after that is not JSON":     `UPDATE lado_approval_bundles SET after_task_ids = '[' WHERE id = 'b-1'`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}

	provider := ladoMigrationProvider(t, db)
	if _, err := provider.DownTo(ctx, version-1); err != nil {
		t.Fatalf("down to %d: %v", version-1, err)
	}
	for _, table := range []string{"lado_approval_bundles", "lado_approval_bundle_items", "lado_plan_approval_waits"} {
		if tableExists(t, db, table) {
			t.Fatalf("%s survived the down migration", table)
		}
	}
	if !tableExists(t, db, "lado_plan_approvals") {
		t.Fatal("the down migration dropped lado_plan_approvals")
	}
	if _, err := provider.UpTo(ctx, version); err != nil {
		t.Fatalf("up to %d again: %v", version, err)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_approval_bundles`); got != 0 {
		t.Errorf("lado_approval_bundles has %d rows after going up again, want none", got)
	}
	mustExec(t, db, insert("b-1", "proposed", "", "NULL", ""))
}
