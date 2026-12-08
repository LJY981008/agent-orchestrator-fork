//go:build !race

package sqlite

import (
	"database/sql"
	"maps"
	"testing"
)

// LADO fork (issue #130): the fork's migration 0216 added (turn_id, sequence)
// indexes for the lineage lookups of a long conversation (#109). Upstream AO
// burns version 216 and answers the same lookups with its _turn_lineage
// indexes, so 0216 no longer ships and forkTurnIndexMigrationVersion takes its
// indexes and its history row away on databases that ran it.
const (
	forkTurnIndexMigrationVersion int64 = 20261208081618535
	// beforeForkTurnIndexMigration is the newest migration that ships below it.
	beforeForkTurnIndexMigration int64 = 20261206130229175
	forkTurnIndexBurnedVersion   int64 = 216
)

// fork0216Up is the Up section, verbatim, of the fork's former
// 0216_conversation_turn_lookup_indexes.sql, which no longer ships. It is what
// every fork database that ran it holds.
const fork0216Up = `
DROP INDEX IF EXISTS idx_conversation_messages_turn;
DROP INDEX IF EXISTS idx_conversation_activities_turn;
CREATE INDEX IF NOT EXISTS idx_conversation_messages_turn_sequence ON conversation_messages(turn_id, sequence);
CREATE INDEX IF NOT EXISTS idx_conversation_activities_turn_sequence ON conversation_activities(turn_id, sequence);
`

// forkTurnSequenceIndexes are the indexes 0216 added, by table.
var forkTurnSequenceIndexes = map[string]string{
	"idx_conversation_messages_turn_sequence":   "conversation_messages",
	"idx_conversation_activities_turn_sequence": "conversation_activities",
}

// upstreamTurnLineageIndexes are the indexes upstream answers the lookups with.
var upstreamTurnLineageIndexes = map[string]string{
	"idx_conversation_messages_turn_lineage":   "conversation_messages",
	"idx_conversation_activities_turn_lineage": "conversation_activities",
}

// presentIndexes returns which of the named indexes db has, by table.
func presentIndexes(t *testing.T, db *sql.DB, names map[string]string) map[string]string {
	t.Helper()
	got := map[string]string{}
	for name := range names {
		var table string
		err := db.QueryRow(`SELECT tbl_name FROM sqlite_master WHERE type = 'index' AND name = ?`, name).Scan(&table)
		switch {
		case err == sql.ErrNoRows:
		case err != nil:
			t.Fatalf("look up index %s: %v", name, err)
		default:
			got[name] = table
		}
	}
	return got
}

// wantForkTurnIndexes checks the fork's indexes against fork and upstream's
// lineage indexes against lineage.
func wantForkTurnIndexes(t *testing.T, db *sql.DB, when string, fork, lineage map[string]string) {
	t.Helper()
	if got := presentIndexes(t, db, forkTurnSequenceIndexes); !maps.Equal(got, fork) {
		t.Fatalf("%s: fork turn indexes = %v, want %v", when, got, fork)
	}
	if got := presentIndexes(t, db, upstreamTurnLineageIndexes); !maps.Equal(got, lineage) {
		t.Fatalf("%s: lineage turn indexes = %v, want %v", when, got, lineage)
	}
}

// historyRows counts version's rows in goose's history, applied or not.
func historyRows(t *testing.T, db *sql.DB, version int64) int {
	t.Helper()
	var rows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM goose_db_version WHERE version_id = ?`, version).Scan(&rows); err != nil {
		t.Fatalf("count history rows of %d: %v", version, err)
	}
	return rows
}

// runFork0216 does to db what the fork's 0216 did: its SQL and its history row.
func runFork0216(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, fork0216Up)
	mustExec(t, db, `INSERT INTO goose_db_version (version_id, is_applied) VALUES (?, 1)`, forkTurnIndexBurnedVersion)
}

func TestForkTurnIndexMigrationNewDatabase(t *testing.T) {
	db := openMigratedTestDB(t)
	wantForkTurnIndexes(t, db, "new database", map[string]string{}, upstreamTurnLineageIndexes)
	if got := historyRows(t, db, forkTurnIndexBurnedVersion); got != 0 {
		t.Fatalf("new database has %d history rows of burned version 216, want none", got)
	}
	if got := historyRows(t, db, forkTurnIndexMigrationVersion); got != 1 {
		t.Fatalf("new database has %d history rows of %d, want 1", got, forkTurnIndexMigrationVersion)
	}
}

// A fork database that ran 0216 on top of 0212 opens with every migration
// upstream shipped since, and comes out with upstream's indexes only and no
// history row for a file that no longer ships.
func TestForkTurnIndexMigrationReplacesFork0216(t *testing.T) {
	db := openMigratedDatabaseCopy(t, 212)
	runFork0216(t, db)
	wantForkTurnIndexes(t, db, "after fork 0216", forkTurnSequenceIndexes, map[string]string{})

	for range 2 {
		if err := migrate(db); err != nil {
			t.Fatalf("migrate a fork database that ran 0216: %v", err)
		}
	}
	wantForkTurnIndexes(t, db, "after migrate", map[string]string{}, upstreamTurnLineageIndexes)
	if got := historyRows(t, db, forkTurnIndexBurnedVersion); got != 0 {
		t.Fatalf("%d history rows of 216 left, want none", got)
	}
	for _, version := range []int64{213, 214, 215, forkTurnIndexMigrationVersion} {
		if got := historyRows(t, db, version); got != 1 {
			t.Fatalf("%d history rows of %d, want 1", got, version)
		}
	}
}

// Version 216 is also an upstream draft number. A database that recorded it
// without the fork's index did not run the fork's 0216, so its row stays.
func TestForkTurnIndexMigrationKeepsOther216Rows(t *testing.T) {
	db := openMigratedDatabaseCopy(t, beforeForkTurnIndexMigration)
	mustExec(t, db, `INSERT INTO goose_db_version (version_id, is_applied) VALUES (?, 1)`, forkTurnIndexBurnedVersion)
	upTo(t, db, forkTurnIndexMigrationVersion)
	if got := historyRows(t, db, forkTurnIndexBurnedVersion); got != 1 {
		t.Fatalf("%d history rows of 216, want the other build's row kept", got)
	}
}

func TestForkTurnIndexMigrationUpAndDown(t *testing.T) {
	db := openMigratedDatabaseCopy(t, beforeForkTurnIndexMigration)
	mustExec(t, db, fork0216Up)
	mustExec(t, db, `INSERT INTO goose_db_version (version_id, is_applied) VALUES (?, 1)`, forkTurnIndexBurnedVersion)
	wantForkTurnIndexes(t, db, "before", forkTurnSequenceIndexes, upstreamTurnLineageIndexes)

	upTo(t, db, forkTurnIndexMigrationVersion)
	wantForkTurnIndexes(t, db, "after up", map[string]string{}, upstreamTurnLineageIndexes)
	if got := historyRows(t, db, forkTurnIndexBurnedVersion); got != 0 {
		t.Fatalf("%d history rows of 216 after up, want none", got)
	}

	downTo(t, db, beforeForkTurnIndexMigration)
	wantForkTurnIndexes(t, db, "after down", forkTurnSequenceIndexes, upstreamTurnLineageIndexes)

	upTo(t, db, forkTurnIndexMigrationVersion)
	wantForkTurnIndexes(t, db, "after a second up", map[string]string{}, upstreamTurnLineageIndexes)
}
