package sqlite

import (
	"database/sql"
	"maps"
	"testing"
)

// turnLookupIndexes are the indexes migration 0216 adds, by the table each one
// belongs to.
var turnLookupIndexes = map[string]string{
	"idx_conversation_messages_turn_sequence":   "conversation_messages",
	"idx_conversation_activities_turn_sequence": "conversation_activities",
}

// handMadeTurnIndexes are the names some databases got the same indexes under
// by hand before 0216 existed. Upstream AO uses these names for indexes of its
// own, so 0216 must leave neither behind.
var handMadeTurnIndexes = map[string]string{
	"idx_conversation_messages_turn":   "conversation_messages",
	"idx_conversation_activities_turn": "conversation_activities",
}

// upstreamTurnIndexMigrations are the Up sections, verbatim, of the upstream AO
// migrations that create and later replace indexes under the hand-made names
// (upstream main as of 2026-12-01). The fork has not merged them yet; once it
// does, they must still apply on a database that already ran 0216.
var upstreamTurnIndexMigrations = []struct{ name, up string }{
	{"20261107181854835_session_delete_child_indexes.sql", `
CREATE INDEX idx_conversation_activities_turn
    ON conversation_activities(turn_id) WHERE turn_id IS NOT NULL;
CREATE INDEX idx_conversation_messages_turn
    ON conversation_messages(turn_id) WHERE turn_id IS NOT NULL;
CREATE INDEX idx_conversation_provider_events_review
    ON conversation_provider_events(review_id) WHERE review_id IS NOT NULL;
`},
	{"20261128072745042_conversation_turn_lineage_indexes.sql", `
DELETE FROM goose_db_version WHERE version_id IN (20261101115405806, 20261126084920915);
DROP INDEX IF EXISTS idx_conversation_messages_turn_lineage;
DROP INDEX IF EXISTS idx_conversation_activities_turn_lineage;
CREATE INDEX idx_conversation_messages_turn_lineage
    ON conversation_messages(turn_id, conversation_id, sequence) WHERE turn_id IS NOT NULL;
CREATE INDEX idx_conversation_activities_turn_lineage
    ON conversation_activities(turn_id, conversation_id, sequence) WHERE turn_id IS NOT NULL;
DROP INDEX IF EXISTS idx_conversation_messages_turn;
DROP INDEX IF EXISTS idx_conversation_activities_turn;
`},
}

// readIndexes returns which of the named indexes db has, and their tables. It
// fails when one of them covers other columns than want.
func readIndexes(t *testing.T, db *sql.DB, names map[string]string, want string) map[string]string {
	t.Helper()
	got := map[string]string{}
	for name := range names {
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
		if columns != want || unique != 0 || partial != 0 {
			t.Fatalf("index %s covers (%s) unique=%d partial=%d, want a plain (%s)", name, columns, unique, partial, want)
		}
		got[name] = table
	}
	return got
}

// wantTurnIndexes checks both the 0216 indexes and the hand-made names.
func wantTurnIndexes(t *testing.T, db *sql.DB, when string, lookup, handMade map[string]string) {
	t.Helper()
	if got := readIndexes(t, db, turnLookupIndexes, "turn_id,sequence"); !maps.Equal(got, lookup) {
		t.Fatalf("%s: turn lookup indexes = %v, want %v", when, got, lookup)
	}
	if got := readIndexes(t, db, handMadeTurnIndexes, "turn_id,sequence"); !maps.Equal(got, handMade) {
		t.Fatalf("%s: hand-made turn indexes = %v, want %v", when, got, handMade)
	}
}

func createHandMadeTurnIndexes(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.Exec(`
CREATE INDEX IF NOT EXISTS idx_conversation_messages_turn ON conversation_messages(turn_id, sequence);
CREATE INDEX IF NOT EXISTS idx_conversation_activities_turn ON conversation_activities(turn_id, sequence);
`); err != nil {
		t.Fatalf("create indexes by hand: %v", err)
	}
}

func TestMigration0216NewDatabaseHasTurnLookupIndexes(t *testing.T) {
	db := openMigratedTestDBIn(t, t.TempDir())
	wantTurnIndexes(t, db, "new database", turnLookupIndexes, map[string]string{})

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
	wantTurnIndexes(t, db, "at 212", map[string]string{}, map[string]string{})

	upTo(t, db, 216)
	wantTurnIndexes(t, db, "after up", turnLookupIndexes, map[string]string{})

	downTo(t, db, 212)
	wantTurnIndexes(t, db, "after down", map[string]string{}, map[string]string{})

	upTo(t, db, 216)
	wantTurnIndexes(t, db, "after a second up", turnLookupIndexes, map[string]string{})
}

// The indexes were created by hand on a running installation before this
// migration existed, under names upstream uses. The upgrade of such a database
// must accept them and take them away.
func TestMigration0216ReplacesHandMadeIndexes(t *testing.T) {
	db := openMigratedDatabaseCopy(t, 212)
	createHandMadeTurnIndexes(t, db)
	wantTurnIndexes(t, db, "made by hand", map[string]string{}, handMadeTurnIndexes)

	if err := migrate(db); err != nil {
		t.Fatalf("migrate a database that already has the indexes: %v", err)
	}
	wantTurnIndexes(t, db, "after up", turnLookupIndexes, map[string]string{})

	downTo(t, db, 212)
	wantTurnIndexes(t, db, "after down", map[string]string{}, map[string]string{})
}

// Merging upstream later runs its migrations on databases that already ran
// 0216, including ones that had the indexes made by hand.
func TestMigration0216LeavesRoomForUpstreamTurnIndexes(t *testing.T) {
	for name, handMade := range map[string]bool{"new": false, "made by hand": true} {
		t.Run(name, func(t *testing.T) {
			db := openMigratedDatabaseCopy(t, 212)
			if handMade {
				createHandMadeTurnIndexes(t, db)
			}
			upTo(t, db, 216)
			for _, upstream := range upstreamTurnIndexMigrations {
				if _, err := db.Exec(upstream.up); err != nil {
					t.Fatalf("upstream %s after 0216: %v", upstream.name, err)
				}
			}
			wantTurnIndexes(t, db, "after upstream", turnLookupIndexes, map[string]string{})
		})
	}
}
