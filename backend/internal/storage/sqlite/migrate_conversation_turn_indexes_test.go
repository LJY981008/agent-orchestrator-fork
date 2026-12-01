package sqlite

import (
	"database/sql"
	"maps"
	"testing"
)

// turnLookupIndexes are the indexes migration 0216 adds, by the table each one
// belongs to.
var turnLookupIndexes = map[string]string{
	"idx_conversation_messages_turn":   "conversation_messages",
	"idx_conversation_activities_turn": "conversation_activities",
}

// readTurnLookupIndexes returns the turn lookup indexes present in db and their
// tables, and fails when one of them covers other columns.
func readTurnLookupIndexes(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	got := map[string]string{}
	for name := range turnLookupIndexes {
		var table, columns string
		var unique, partial int
		if err := db.QueryRow(`SELECT COALESCE(MAX(m.tbl_name), ''),
			COALESCE((SELECT group_concat(name, ',') FROM (SELECT name FROM pragma_index_info(?1) ORDER BY seqno)), ''),
			COALESCE(MAX(l."unique"), 0), COALESCE(MAX(l.partial), 0)
			FROM sqlite_master AS m JOIN pragma_index_list(m.tbl_name) AS l ON l.name = m.name
			WHERE m.type = 'index' AND m.name = ?1`, name).Scan(&table, &columns, &unique, &partial); err != nil {
			t.Fatalf("read index %s: %v", name, err)
		}
		if table == "" {
			continue
		}
		if columns != "turn_id,sequence" || unique != 0 || partial != 0 {
			t.Fatalf("index %s covers (%s) unique=%d partial=%d, want a plain (turn_id,sequence)", name, columns, unique, partial)
		}
		got[name] = table
	}
	return got
}

func wantTurnLookupIndexes(t *testing.T, db *sql.DB, when string, want map[string]string) {
	t.Helper()
	if got := readTurnLookupIndexes(t, db); !maps.Equal(got, want) {
		t.Fatalf("%s: turn lookup indexes = %v, want %v", when, got, want)
	}
}

func TestMigration0216NewDatabaseHasTurnLookupIndexes(t *testing.T) {
	db := openMigratedTestDBIn(t, t.TempDir())
	wantTurnLookupIndexes(t, db, "new database", turnLookupIndexes)

	// Versions 213 to 215 are left to upstream. Recording them as applied here
	// would make upstream's files be skipped silently when they arrive.
	var recorded int
	if err := db.QueryRow(`SELECT COUNT(*) FROM goose_db_version WHERE version_id BETWEEN 213 AND 215`).Scan(&recorded); err != nil {
		t.Fatal(err)
	}
	if recorded != 0 {
		t.Fatalf("%d upstream versions recorded as applied, want none", recorded)
	}
}

func TestMigration0216UpAndDown(t *testing.T) {
	db := openMigratedDatabaseCopy(t, 212)
	wantTurnLookupIndexes(t, db, "at 212", map[string]string{})

	upTo(t, db, 216)
	wantTurnLookupIndexes(t, db, "after up", turnLookupIndexes)

	downTo(t, db, 212)
	wantTurnLookupIndexes(t, db, "after down", map[string]string{})

	upTo(t, db, 216)
	wantTurnLookupIndexes(t, db, "after a second up", turnLookupIndexes)
}

// The indexes were created by hand on a running installation before this
// migration existed, so the upgrade of such a database must accept them.
func TestMigration0216AcceptsHandMadeIndexes(t *testing.T) {
	db := openMigratedDatabaseCopy(t, 212)
	if _, err := db.Exec(`
CREATE INDEX IF NOT EXISTS idx_conversation_messages_turn ON conversation_messages(turn_id, sequence);
CREATE INDEX IF NOT EXISTS idx_conversation_activities_turn ON conversation_activities(turn_id, sequence);
`); err != nil {
		t.Fatalf("create indexes by hand: %v", err)
	}

	if err := migrate(db); err != nil {
		t.Fatalf("migrate a database that already has the indexes: %v", err)
	}
	wantTurnLookupIndexes(t, db, "after up", turnLookupIndexes)

	downTo(t, db, 212)
	wantTurnLookupIndexes(t, db, "after down", map[string]string{})
}
