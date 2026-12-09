//go:build !race

package sqlite

import (
	"context"
	"database/sql"
	"slices"
	"testing"
)

// The test file keeps two top-level tests: the sqlite-race CI shards split
// this package's tests by measured time, and every migration test opens a
// whole database (knowledge note sqlite-race-shard-shift).

// ladoMigrationReservationColumns are 0023's columns in order.
var ladoMigrationReservationColumns = []string{"id", "project_id", "task_id", "repo", "track", "number", "width",
	"reserved_at", "released_at", "released_reason"}

// ladoMigrationReservationIndexes are 0023's partial unique indexes with
// their columns in order.
var ladoMigrationReservationIndexes = []struct {
	name    string
	columns []string
}{
	{"lado_migration_reservations_open_number", []string{"project_id", "repo", "track", "number"}},
	{"lado_migration_reservations_open_task", []string{"task_id", "repo", "track"}},
}

// ladoIndexColumns reads an index's columns in order.
func ladoIndexColumns(t *testing.T, db *sql.DB, index string) []string {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM pragma_index_info('` + index + `') ORDER BY seqno`)
	if err != nil {
		t.Fatalf("read %s columns: %v", index, err)
	}
	defer func() { _ = rows.Close() }()
	var columns []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan %s column: %v", index, err)
		}
		columns = append(columns, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read %s columns: %v", index, err)
	}
	return columns
}

// 0023 creates lado_migration_reservations with its checks and two partial
// unique indexes over the open rows, and without a trigger or a foreign key.
func TestLadoMigrate0023MigrationReservationsTable(t *testing.T) {
	db := openLadoDatabase(t, 1)
	if got, want := appliedVersion(t, db, ladoVersionTable), latestLadoMigration(t); got != want || got < 23 {
		t.Fatalf("%s = %d, want %d", ladoVersionTable, got, want)
	}
	const table = "lado_migration_reservations"
	if got := tableColumns(t, db, table); !slices.Equal(got, ladoMigrationReservationColumns) {
		t.Errorf("%s columns = %v, want %v", table, got, ladoMigrationReservationColumns)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM pragma_foreign_key_list('`+table+`')`); got != 0 {
		t.Errorf("%s has %d foreign keys, want none", table, got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND tbl_name = '`+table+`'`); got != 0 {
		t.Errorf("%s has %d triggers, want none", table, got)
	}
	for _, index := range ladoMigrationReservationIndexes {
		if got := countRows(t, db, `SELECT COUNT(*) FROM pragma_index_list('`+table+`')
			WHERE name = '`+index.name+`' AND "unique" = 1 AND partial = 1`); got != 1 {
			t.Errorf("%s is not a partial unique index of %s", index.name, table)
		}
		if got := countRows(t, db, `SELECT COUNT(*) FROM sqlite_master
			WHERE type = 'index' AND name = '`+index.name+`' AND sql LIKE '%WHERE released_at IS NULL'`); got != 1 {
			t.Errorf("%s does not cover only the open rows", index.name)
		}
		columns := ladoIndexColumns(t, db, index.name)
		if !slices.Equal(columns, index.columns) {
			t.Errorf("%s columns = %v, want %v", index.name, columns, index.columns)
		}
	}

	insert := `INSERT INTO lado_migration_reservations (id, project_id, task_id, repo, track, number, width, reserved_at)
		VALUES (?, ?, ?, ?, 'backend/migrations_lado', ?, 4, CURRENT_TIMESTAMP)`
	mustExec(t, db, insert, "r1", "p", "t1", "", 23)
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_migration_reservations
		WHERE id = 'r1' AND released_at IS NULL AND released_reason = ''`); got != 1 {
		t.Error("a new reservation is not open with an empty reason")
	}
	// Other repositories, tracks and projects may hold the same number, and a
	// task may hold one number per repository and track.
	mustExec(t, db, insert, "r2", "p", "t2", "back", 23)
	mustExec(t, db, insert, "r3", "q", "t3", "", 23)
	mustExec(t, db, insert, "r4", "p", "t2", "", 24)
	if _, err := db.Exec(insert, "r5", "p", "t4", "", 23); err == nil {
		t.Error("a second open reservation of the same number was accepted")
	}
	if _, err := db.Exec(insert, "r5", "p", "t1", "", 25); err == nil {
		t.Error("a second open reservation of the task on the same track was accepted")
	}
	// A released row leaves the number and the task's track free.
	for _, reason := range []string{"cancelled", "superseded", "renumbered"} {
		mustExec(t, db, `UPDATE lado_migration_reservations SET released_at = CURRENT_TIMESTAMP, released_reason = ? WHERE id = 'r1'`, reason)
	}
	mustExec(t, db, insert, "r5", "p", "t4", "", 23)
	mustExec(t, db, insert, "r6", "p", "t1", "", 25)

	for name, query := range map[string]string{
		"an empty project":          `UPDATE lado_migration_reservations SET project_id = '' WHERE id = 'r2'`,
		"an empty task":             `UPDATE lado_migration_reservations SET task_id = '' WHERE id = 'r2'`,
		"an empty track":            `UPDATE lado_migration_reservations SET track = '' WHERE id = 'r2'`,
		"a null repo":               `UPDATE lado_migration_reservations SET repo = NULL WHERE id = 'r2'`,
		"number zero":               `UPDATE lado_migration_reservations SET number = 0 WHERE id = 'r2'`,
		"width zero":                `UPDATE lado_migration_reservations SET width = 0 WHERE id = 'r2'`,
		"no reservation time":       `UPDATE lado_migration_reservations SET reserved_at = NULL WHERE id = 'r2'`,
		"another reason":            `UPDATE lado_migration_reservations SET released_at = CURRENT_TIMESTAMP, released_reason = 'merged' WHERE id = 'r2'`,
		"a release without reason":  `UPDATE lado_migration_reservations SET released_at = CURRENT_TIMESTAMP WHERE id = 'r2'`,
		"a reason without release":  `UPDATE lado_migration_reservations SET released_reason = 'cancelled' WHERE id = 'r2'`,
		"a reopened release reason": `UPDATE lado_migration_reservations SET released_at = NULL WHERE id = 'r1'`,
		"a second row with an id":   `INSERT INTO lado_migration_reservations (id, project_id, task_id, track, number, width, reserved_at) VALUES ('r2', 'z', 'z', 'm', 1, 4, CURRENT_TIMESTAMP)`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// Down from 0023 drops only its table and indexes and keeps 0022's rows;
// going up again brings it back empty.
func TestLadoMigrate0023StepsKeep0022(t *testing.T) {
	ctx := context.Background()
	db := openLadoDatabase(t, 1)
	mustExec(t, db, `INSERT INTO lado_chat_retention (id, enabled, updated_at) VALUES (1, 1, CURRENT_TIMESTAMP)`)
	mustExec(t, db, `INSERT INTO lado_migration_reservations (id, project_id, task_id, track, number, width, reserved_at)
		VALUES ('r1', 'p', 't', 'migrations_lado', 23, 4, CURRENT_TIMESTAMP)`)

	provider := ladoMigrationProvider(t, db)
	if _, err := provider.DownTo(ctx, 23); err != nil {
		t.Fatalf("down to 0023: %v", err)
	}
	if _, err := provider.Down(ctx); err != nil {
		t.Fatalf("down from 0023: %v", err)
	}
	if got := appliedVersion(t, db, ladoVersionTable); got != 22 {
		t.Fatalf("%s after the down migration = %d, want 22", ladoVersionTable, got)
	}
	if tableExists(t, db, "lado_migration_reservations") {
		t.Fatal("lado_migration_reservations survived the 0023 down migration")
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE name LIKE 'lado_migration_reservations%'`); got != 0 {
		t.Fatalf("%d objects of 0023 survived the down migration", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_chat_retention WHERE enabled = 1`); got != 1 {
		t.Fatalf("0022 rows after the down migration = %d, want 1", got)
	}

	if _, err := provider.UpByOne(ctx); err != nil {
		t.Fatalf("up to 0023: %v", err)
	}
	if got := appliedVersion(t, db, ladoVersionTable); got != 23 {
		t.Fatalf("%s after the up migration = %d, want 23", ladoVersionTable, got)
	}
	if got := tableColumns(t, db, "lado_migration_reservations"); !slices.Equal(got, ladoMigrationReservationColumns) {
		t.Errorf("columns after the round trip = %v, want %v", got, ladoMigrationReservationColumns)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_migration_reservations`); got != 0 {
		t.Errorf("lado_migration_reservations after the round trip has %d rows, want 0", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name LIKE 'lado_migration_reservations_open_%'`); got != 2 {
		t.Errorf("indexes after the round trip = %d, want 2", got)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up to the latest: %v", err)
	}
	if got, want := appliedVersion(t, db, ladoVersionTable), latestLadoMigration(t); got != want {
		t.Fatalf("%s = %d, want %d", ladoVersionTable, got, want)
	}
}
