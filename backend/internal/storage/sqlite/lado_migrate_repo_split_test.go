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

// The repository split migration (#119) adds lado_setup_items.project_id,
// empty for the items that were there, makes one live item per tool, kind,
// name and owner, and creates the split tables with their change triggers.
// Its down migration ends the live project items before it drops the column,
// and brings the old index back.
func TestLadoMigrateRepoSplit(t *testing.T) {
	ctx := context.Background()
	version := ladoMigrationVersion(t, "lado_setup_repo_split")
	db := openLadoDatabase(t, 1)
	if got := appliedVersion(t, db, ladoVersionTable); got < version {
		t.Fatalf("%s = %d, want at least %d", ladoVersionTable, got, version)
	}
	provider := ladoMigrationProvider(t, db)

	// An item that was there before the migration stays global.
	if _, err := provider.DownTo(ctx, version-1); err != nil {
		t.Fatalf("down to %d: %v", version-1, err)
	}
	mustExec(t, db, `INSERT INTO lado_setup_items (id, tool, kind, name, created_at)
		VALUES ('old', 'claude-code', 'setting', 'model', CURRENT_TIMESTAMP)`)
	// Up to the end of the track, not just this migration: the change
	// triggers below include those of tables later migrations create.
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up from %d: %v", version-1, err)
	}
	// Open recreates the change triggers after the LADO track; dropping the
	// tables above dropped theirs.
	if err := dropLadoCDCTriggers(db); err != nil {
		t.Fatal(err)
	}
	for _, statement := range ladoCDCTriggers {
		mustExec(t, db, statement)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_setup_items WHERE id = 'old' AND project_id = ''`); got != 1 {
		t.Fatal("the item that was there is not global")
	}
	if got := ladoIndexColumns(t, db, "lado_setup_items_live"); !slices.Equal(got, []string{"tool", "kind", "name", "project_id"}) {
		t.Errorf("live index columns = %v", got)
	}

	// The global item and a project item of the same name are live together;
	// a project holds a name once, and another project holds it too.
	insertItem := func(id, kind, project string) error {
		_, err := db.Exec(`INSERT INTO lado_setup_items (id, tool, kind, name, project_id, created_at)
			VALUES (?, 'claude-code', ?, 'model', ?, CURRENT_TIMESTAMP)`, id, kind, project)
		return err
	}
	for _, row := range [][3]string{{"p-model", "setting", "p"}, {"q-model", "setting", "q"}, {"p-agent", "agent", "p"}} {
		if err := insertItem(row[0], row[1], row[2]); err != nil {
			t.Fatalf("item %v: %v", row, err)
		}
	}
	if err := insertItem("p-model-2", "setting", "p"); err == nil || !strings.Contains(err.Error(), "UNIQUE constraint failed") {
		t.Fatalf("second live item of a project: err = %v, want the UNIQUE refusal", err)
	}
	if err := insertItem("global-2", "setting", ""); err == nil || !strings.Contains(err.Error(), "UNIQUE constraint failed") {
		t.Fatalf("second live global item: err = %v, want the UNIQUE refusal", err)
	}
	mustExec(t, db, `UPDATE lado_setup_items SET deleted_at = CURRENT_TIMESTAMP WHERE id = 'p-model'`)
	if err := insertItem("p-model-2", "setting", "p"); err != nil {
		t.Fatalf("project item after deleting the live one: %v", err)
	}
	for _, statement := range []string{
		`INSERT INTO lado_setup_items (id, tool, kind, name, project_id, created_at) VALUES ('x', 'claude-code', 'mcp_server', 'gh', 'p', CURRENT_TIMESTAMP)`,
		`INSERT INTO lado_setup_items (id, tool, kind, name, project_id, created_at) VALUES ('x', 'claude-code', 'instructions', 'CLAUDE.md', 'p', CURRENT_TIMESTAMP)`,
		`INSERT INTO lado_setup_items (id, tool, kind, name, project_id, created_at) VALUES ('x', 'codex', 'setting', 'model', 'p', CURRENT_TIMESTAMP)`,
	} {
		if _, err := db.Exec(statement); err == nil || !strings.Contains(err.Error(), "CHECK constraint failed") {
			t.Errorf("%s: err = %v, want the CHECK refusal", statement, err)
		}
	}

	for table, want := range map[string][]string{
		"lado_setup_repo_splits": {"id", "project_id", "state", "abandon_reason", "task_id", "revert_task_id", "base_ref", "base_commit",
			"plan_sha256", "proof_nonce", "os", "actor", "error", "created_at", "activated_at", "revert_requested_at", "ended_at", "updated_at"},
		"lado_setup_repo_split_entries": {"split_id", "position", "target", "tool", "kind", "name", "repo_path", "repo_key",
			"original_sha256", "content_kind", "content_sha256", "size_bytes", "executable", "instruction_target", "connector_key",
			"entry_state", "skip_reason", "item_id", "connector_id", "rules_before_sha256", "rules_after_sha256"},
	} {
		if got := tableColumns(t, db, table); !slices.Equal(got, want) {
			t.Errorf("%s columns = %v, want %v", table, got, want)
		}
		if got := countRows(t, db, `SELECT COUNT(*) FROM pragma_foreign_key_list('`+table+`') WHERE substr("table", 1, 5) <> 'lado_'`); got != 0 {
			t.Errorf("%s has %d FOREIGN KEYs to upstream tables, want none", table, got)
		}
	}
	if got := ladoIndexColumns(t, db, "lado_setup_repo_splits_open"); !slices.Equal(got, []string{"project_id"}) {
		t.Errorf("open split index columns = %v", got)
	}

	// The split's change triggers publish lado_setup in its project.
	mustExec(t, db, `INSERT INTO projects (id, path, registered_at) VALUES ('p', '/p', CURRENT_TIMESTAMP)`)
	var seq int64
	if err := db.QueryRow(`SELECT COALESCE(MAX(seq), 0) FROM change_log`).Scan(&seq); err != nil {
		t.Fatal(err)
	}
	step := func(statement string, wantChanges int) {
		t.Helper()
		mustExec(t, db, statement)
		var n int
		var last int64
		if err := db.QueryRow(`SELECT COUNT(*), COALESCE(MAX(seq), ?) FROM change_log
			WHERE seq > ? AND project_id = 'p' AND session_id IS NULL AND event_type = 'session_updated'
			AND json_extract(payload, '$.kind') = 'lado_setup' AND json_extract(payload, '$.projectId') = 'p'
			AND json_extract(payload, '$.splitId') = 's1'`, seq, seq).Scan(&n, &last); err != nil {
			t.Fatalf("%s: read change_log: %v", statement, err)
		}
		if n != wantChanges {
			t.Errorf("%s: %d lado_setup changes, want %d", statement, n, wantChanges)
		}
		seq = last
	}
	commit, hash := strings.Repeat("c", 40), strings.Repeat("a", 64)
	insertSplit := func(id, project, state, extra, values string) string {
		return `INSERT INTO lado_setup_repo_splits (id, project_id, state, base_commit, plan_sha256, os, actor, created_at, updated_at` + extra + `)
			VALUES ('` + id + `', '` + project + `', '` + state + `', '` + commit + `', '` + hash + `', 'linux', 'human', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP` + values + `)`
	}
	step(insertSplit("s1", "p", "pending_merge", "", ""), 1)
	insertEntry := func(position, target, kind, key, extra, values string) string {
		return `INSERT INTO lado_setup_repo_split_entries (split_id, position, target, tool, kind, name, repo_path, repo_key,
				original_sha256, content_kind, content_sha256, size_bytes` + extra + `)
			VALUES ('s1', ` + position + `, '` + target + `', 'claude-code', '` + kind + `', 'n', 'f', '` + key + `', '` + hash + `', 'json', '` + hash + `', 3` + values + `)`
	}
	step(insertEntry("0", "item", "setting", "model", "", ""), 1)
	step(insertEntry("1", "connector", "mcp_server", "gh", ", connector_key", ", 'gh'"), 1)
	step(insertEntry("2", "instructions", "instructions", "", ", instruction_target", ", 'both'"), 1)
	step(`UPDATE lado_setup_repo_split_entries SET connector_id = 'c1' WHERE split_id = 's1' AND position = 1`, 1)
	step(`UPDATE lado_setup_repo_splits SET task_id = 't1', updated_at = CURRENT_TIMESTAMP WHERE id = 's1'`, 1)
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_setup_repo_split_entries WHERE split_id = 's1' AND entry_state = 'pending' AND executable = 0`); got != 3 {
		t.Errorf("%d entries are pending by default, want 3", got)
	}

	// One open split per project; ended ones do not count.
	if _, err := db.Exec(insertSplit("s2", "p", "reverting", ", activated_at, revert_requested_at", ", CURRENT_TIMESTAMP, CURRENT_TIMESTAMP")); err == nil ||
		!strings.Contains(err.Error(), "UNIQUE constraint failed") {
		t.Fatalf("second open split: err = %v, want the UNIQUE refusal", err)
	}
	mustExec(t, db, insertSplit("s3", "p", "abandoned", ", abandon_reason, ended_at", ", 'discarded', CURRENT_TIMESTAMP"))
	mustExec(t, db, insertSplit("s4", "p", "active", ", activated_at", ", CURRENT_TIMESTAMP"))
	mustExec(t, db, insertSplit("s5", "q", "pending_merge", "", ""))
	for name, statement := range map[string]string{
		"an unknown state":           insertSplit("x", "r", "merged", "", ""),
		"no project":                 insertSplit("x", "", "pending_merge", "", ""),
		"abandoned without a reason": insertSplit("x", "r", "abandoned", ", ended_at", ", CURRENT_TIMESTAMP"),
		"a reason while pending":     insertSplit("x", "r", "pending_merge", ", abandon_reason", ", 'discarded'"),
		"an unknown reason":          insertSplit("x", "r", "abandoned", ", abandon_reason, ended_at", ", 'gone', CURRENT_TIMESTAMP"),
		"reverted without an end":    insertSplit("x", "r", "reverted", ", activated_at", ", CURRENT_TIMESTAMP"),
		"active without activation":  insertSplit("x", "r", "active", "", ""),
		"activated while pending":    insertSplit("x", "r", "pending_merge", ", activated_at", ", CURRENT_TIMESTAMP"),
		"reverting without request":  insertSplit("x", "r", "reverting", ", activated_at", ", CURRENT_TIMESTAMP"),
		"a short base commit": `INSERT INTO lado_setup_repo_splits (id, project_id, state, base_commit, plan_sha256, os, actor, created_at, updated_at)
			VALUES ('x', 'r', 'pending_merge', 'abc', '` + hash + `', 'linux', 'human', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		"an item entry of a codex tool": strings.Replace(insertEntry("9", "item", "setting", "k", "", ""), "'claude-code'", "'codex'", 1),
		"an item entry of an mcp kind":  insertEntry("9", "item", "mcp_server", "k", "", ""),
		"instructions without target":   insertEntry("9", "instructions", "instructions", "k", "", ""),
		"a connector without a key":     insertEntry("9", "connector", "mcp_server", "k", "", ""),
		"a skipped item":                insertEntry("9", "item", "setting", "k", ", entry_state, skip_reason", ", 'skipped', 'connector_key_taken'"),
		"skipped without a reason":      insertEntry("9", "connector", "mcp_server", "k", ", connector_key, entry_state", ", 'k', 'skipped'"),
		"a connector id on an item":     insertEntry("9", "item", "setting", "k", ", connector_id", ", 'c'"),
		"rules hashes on an item":       insertEntry("9", "item", "setting", "k", ", rules_after_sha256", ", '"+hash+"'"),
		"an unknown entry state":        insertEntry("9", "item", "setting", "k", ", entry_state", ", 'done'"),
	} {
		if _, err := db.Exec(statement); err == nil || !strings.Contains(err.Error(), "CHECK constraint failed") {
			t.Errorf("%s: err = %v, want the CHECK refusal", name, err)
		}
	}
	for name, statement := range map[string]string{
		"a position twice":       insertEntry("0", "item", "setting", "other", "", ""),
		"a path and key twice":   insertEntry("9", "item", "setting", "model", "", ""),
		"an entry of no split":   strings.Replace(insertEntry("9", "item", "setting", "k", "", ""), "'s1'", "'none'", 1),
		"an item that is absent": insertEntry("9", "item", "setting", "k", ", item_id", ", 'none'"),
	} {
		if _, err := db.Exec(statement); err == nil || !strings.Contains(err.Error(), "constraint failed") {
			t.Errorf("%s: err = %v, want a constraint refusal", name, err)
		}
	}

	// Down ends the live project items, drops the split tables and the column
	// and brings back the old index; the global item stays live.
	if _, err := provider.DownTo(ctx, version-1); err != nil {
		t.Fatalf("down to %d with project items: %v", version-1, err)
	}
	for _, table := range []string{"lado_setup_repo_splits", "lado_setup_repo_split_entries"} {
		if tableExists(t, db, table) {
			t.Errorf("%s survived the down migration", table)
		}
	}
	if got := tableColumns(t, db, "lado_setup_items"); slices.Contains(got, "project_id") {
		t.Errorf("project_id survived the down migration: %v", got)
	}
	if got := ladoIndexColumns(t, db, "lado_setup_items_live"); !slices.Equal(got, []string{"tool", "kind", "name"}) {
		t.Errorf("live index columns after down = %v", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_setup_items WHERE deleted_at IS NULL AND restored_at IS NULL`); got != 1 {
		t.Errorf("%d live items after down, want only the global one", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_setup_items WHERE id = 'old' AND deleted_at IS NULL`); got != 1 {
		t.Error("the global item ended with the down migration")
	}
	if _, err := provider.UpTo(ctx, version); err != nil {
		t.Fatalf("up to %d again: %v", version, err)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_setup_repo_splits`); got != 0 {
		t.Errorf("lado_setup_repo_splits has %d rows after going up again, want none", got)
	}
}
