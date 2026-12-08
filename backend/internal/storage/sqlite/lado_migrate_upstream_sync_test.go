//go:build !race

package sqlite

// LADO fork (issue #130): the first upstream sync. A fork database stands at
// upstream's 0212, the fork's former 0216, and the LADO track. The merged build
// must open it with every upstream migration and repair, leave the LADO rows,
// the audit chain and the LADO change triggers as they were, and keep the
// upstream timestamp repair off the LADO tables.

import (
	"context"
	"database/sql"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	sqlitestore "github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/store"
)

// forkAuditEvents is how many audit entries the fork database holds.
const forkAuditEvents = 3

// seedForkDatabase writes, into dir, the database a fork build at 0216 left:
// upstream's migrations through 0212, the fork's 0216 and its history row, the
// LADO track with its change triggers, and LADO rows, among them an execution
// of a session and a hash-chained audit log written by the fork's store.
func seedForkDatabase(t *testing.T, dir string) {
	t.Helper()
	db := openMigratedDatabaseCopyAt(t, dir, 212, pragmas)
	runFork0216(t, db)
	if err := migrateLado(db); err != nil {
		t.Fatalf("apply the LADO track at 0216: %v", err)
	}
	mustExec(t, db, `INSERT INTO projects (id, path, registered_at) VALUES ('p', '/p', CURRENT_TIMESTAMP)`)
	mustExec(t, db, `INSERT INTO sessions (id, project_id, num, created_at, updated_at, activity_last_at)
		VALUES ('session', 'p', 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)
	insertLadoExecutionFixture(t, db)
	insertLadoVerifyRow(t, db, "lado_verifications")
	mustExec(t, db, `INSERT INTO lado_session_watch (session_id, task_id, created_at, updated_at)
		VALUES ('session', 'task', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)

	// The fork's store wrote the log through the plain driver, with its times
	// in UTC as modernc stores them: a form the upstream repair calls legacy.
	st := sqlitestore.NewStore(db, db)
	at := time.Date(2026, 12, 1, 8, 30, 15, 123456789, time.FixedZone("KST", 9*60*60))
	for i := range forkAuditEvents {
		if _, err := st.AppendLadoAuditEvent(context.Background(), domain.LadoAuditEvent{
			At: at.Add(time.Duration(i) * time.Minute), Actor: "human", Action: "plan.approve",
			SubjectKind: "task", SubjectID: "task", Payload: []byte(`{"n":` + strconv.Itoa(i) + `}`),
		}); err != nil {
			t.Fatalf("append fork audit event: %v", err)
		}
	}
	if broken, err := st.VerifyLadoAuditChain(context.Background()); err != nil || broken != 0 {
		t.Fatalf("fork audit chain before the upgrade: broken at %d, err %v", broken, err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close fork database: %v", err)
	}
}

// ladoDump returns every row of every lado_ table as stored, each value
// quoted by SQLite, so a rewrite of any value shows even where a driver would
// read both forms as the same time.
func ladoDump(t *testing.T, db *sql.DB) []string {
	t.Helper()
	tables := querySQLiteNames(t, db, `SELECT name FROM sqlite_master WHERE type = 'table' AND name LIKE 'lado\_%' ESCAPE '\' ORDER BY name`)
	var dump []string
	for _, table := range tables {
		columns := querySQLiteNames(t, db, `SELECT name FROM pragma_table_info(?) ORDER BY cid`, table)
		quoted := make([]string, len(columns))
		for i, column := range columns {
			quoted[i] = "quote(" + quoteSQLiteIdent(column) + ")"
		}
		rows := querySQLiteNames(t, db, `SELECT `+strings.Join(quoted, ` || ',' || `)+` FROM `+quoteSQLiteIdent(table))
		for _, row := range rows {
			dump = append(dump, table+": "+row)
		}
	}
	slices.Sort(dump)
	return dump
}

func querySQLiteNames(t *testing.T, db *sql.DB, query string, args ...any) []string {
	t.Helper()
	rows, err := db.Query(query, args...)
	if err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			t.Fatalf("scan %q: %v", query, err)
		}
		out = append(out, value)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read %q: %v", query, err)
	}
	return out
}

// ladoTimestampTriggers lists the upstream timestamp repair's triggers on
// lado_ tables.
func ladoTimestampTriggers(t *testing.T, db *sql.DB) []string {
	t.Helper()
	return querySQLiteNames(t, db, `SELECT name FROM sqlite_master WHERE type = 'trigger'
		AND name GLOB 'ao_timestamp_*' AND tbl_name LIKE 'lado\_%' ESCAPE '\'`)
}

func TestMergedBuildOpensForkDatabaseAt0216(t *testing.T) {
	dir := t.TempDir()
	seedForkDatabase(t, dir)

	before := openLadoInspection(t, dir)
	if got := historyRows(t, before, forkTurnIndexBurnedVersion); got != 1 {
		t.Fatalf("fork database has %d history rows of 216, want 1", got)
	}
	ladoBefore := ladoDump(t, before)
	ladoVersionsBefore := querySQLiteNames(t, before, `SELECT version_id || ',' || is_applied FROM lado_goose_db_version ORDER BY id`)
	if len(ladoBefore) == 0 {
		t.Fatal("the fork database holds no LADO rows")
	}
	if err := before.Close(); err != nil {
		t.Fatalf("close inspection: %v", err)
	}

	// The production open, then its background timestamp repair, twice: a
	// second start must find nothing left to do.
	for open := range 2 {
		repaired := make(chan struct{})
		st, err := openWithTimestampOptions(dir, timestampOpenOptions{fenceBudget: time.Minute, repairDone: repaired})
		if err != nil {
			t.Fatalf("open %d of the fork database with the merged build: %v", open+1, err)
		}
		select {
		case <-repaired:
		case <-time.After(time.Minute):
			t.Fatal("background timestamp repair did not finish")
		}
		if broken, err := st.VerifyLadoAuditChain(context.Background()); err != nil || broken != 0 {
			t.Fatalf("audit chain after open %d: broken at %d, err %v", open+1, broken, err)
		}
		if err := st.Close(); err != nil {
			t.Fatalf("close store: %v", err)
		}
	}

	db := openLadoInspection(t, dir)

	// Upstream's provider-switching repair moves a 216 row only on databases
	// that already had its table; this one did not, so the migration ran for
	// real and the row went with the fork's indexes.
	if got := historyRows(t, db, forkTurnIndexBurnedVersion); got != 0 {
		t.Fatalf("%d history rows of 216 left, want none", got)
	}
	if got := historyRows(t, db, providerSwitchingVersion); got != 1 {
		t.Fatalf("%d history rows of provider switching, want 1", got)
	}
	if !tableExists(t, db, "session_terminal_turns") {
		t.Fatal("session_terminal_turns missing: provider switching was recorded without running")
	}
	for table, column := range map[string]string{"sessions": "launch_options", "conversations": "auto_compact_window"} {
		if !slices.Contains(tableColumns(t, db, table), column) {
			t.Fatalf("%s.%s missing: provider switching was recorded without running", table, column)
		}
	}
	upstream, err := expectedMigrationVersion()
	if err != nil {
		t.Fatalf("expected migration version: %v", err)
	}
	if got := appliedVersion(t, db, "goose_db_version"); got != upstream {
		t.Fatalf("goose_db_version = %d, want %d", got, upstream)
	}
	for _, version := range []int64{213, 214, 215, forkTurnIndexMigrationVersion} {
		if got := historyRows(t, db, version); got != 1 {
			t.Fatalf("%d history rows of %d, want 1", got, version)
		}
	}
	wantForkTurnIndexes(t, db, "after the upgrade", map[string]string{}, upstreamTurnLineageIndexes)

	// The session upstream's migrations rebuilt and altered is still there.
	var sessions int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE id = 'session'`).Scan(&sessions); err != nil || sessions != 1 {
		t.Fatalf("session rows = %d (err %v), want the fork's session kept", sessions, err)
	}

	// LADO is as it was: its track, every row byte for byte, its triggers.
	if got := querySQLiteNames(t, db, `SELECT version_id || ',' || is_applied FROM lado_goose_db_version ORDER BY id`); !slices.Equal(got, ladoVersionsBefore) {
		t.Fatalf("lado_goose_db_version changed:\n  before %v\n  after  %v", ladoVersionsBefore, got)
	}
	if after := ladoDump(t, db); !slices.Equal(after, ladoBefore) {
		t.Fatalf("LADO rows changed:\n  before %q\n  after  %q", ladoBefore, after)
	}
	triggers := querySQLiteNames(t, db, `SELECT name FROM sqlite_master WHERE type = 'trigger' AND name GLOB 'lado_cdc_*'`)
	if len(triggers) != len(ladoCDCTriggers) {
		t.Fatalf("%d LADO change triggers after the upgrade, want %d", len(triggers), len(ladoCDCTriggers))
	}
	if got := ladoTimestampTriggers(t, db); len(got) != 0 {
		t.Fatalf("timestamp repair triggers on LADO tables: %v", got)
	}
	var progress int
	if err := db.QueryRow(`SELECT COUNT(*) FROM timestamp_repair_progress WHERE table_name LIKE 'lado\_%' ESCAPE '\'`).Scan(&progress); err != nil || progress != 0 {
		t.Fatalf("timestamp repair progress rows for LADO tables = %d (err %v), want none", progress, err)
	}

	// The triggers still publish: an execution's change reaches change_log on
	// its session.
	published := func() int {
		t.Helper()
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM change_log WHERE session_id = 'session'
			AND json_extract(payload, '$.kind') = 'lado_execution'`).Scan(&n); err != nil {
			t.Fatalf("count published LADO execution changes: %v", err)
		}
		return n
	}
	earlier := published()
	mustExec(t, db, `UPDATE lado_verifications SET outcome = 'pass'`)
	if got := published() - earlier; got != 1 {
		t.Fatalf("an outcome change published %d LADO execution changes, want 1", got)
	}
}

// The upstream repair rewrites a legacy time with an UPDATE. On
// lado_audit_events that UPDATE aborts, so the repair must leave every LADO
// table alone, and a pass must not install its tracking triggers there.
func TestTimestampRepairLeavesLadoTablesAlone(t *testing.T) {
	db := openLadoDatabase(t, 1)
	legacy := "2026-12-01 17:30:15.123456789+09:00"
	mustExec(t, db, `INSERT INTO lado_audit_events (at, actor, action, subject_kind, subject_id, payload_json, prev_sha256)
		VALUES (?, 'system', 'fixture', 'project', 'p', '{}', ?)`, legacy, strings.Repeat("0", 64))
	mustExec(t, db, `INSERT INTO lado_tasks (id, project_id, issue_repo, issue_ref, created_at, updated_at)
		VALUES ('task', 'p', 'github:o/r', 'github:o/r#1', ?, ?)`, legacy, legacy)

	columns, err := timestampColumns(context.Background(), db)
	if err != nil {
		t.Fatalf("list timestamp columns: %v", err)
	}
	for _, column := range columns {
		if strings.HasPrefix(column.table, "lado_") {
			t.Fatalf("timestamp repair would cover %s.%s", column.table, column.column)
		}
	}
	if len(columns) == 0 {
		t.Fatal("timestamp repair covers no column at all")
	}

	if err := repairTimestamps(context.Background(), db); err != nil {
		t.Fatalf("repair timestamps: %v", err)
	}
	// quote() reads the stored text; the driver would format a TIMESTAMP.
	for _, query := range []string{`SELECT quote(at) FROM lado_audit_events`, `SELECT quote(created_at) FROM lado_tasks`} {
		if got, want := querySQLiteNames(t, db, query), []string{"'" + legacy + "'"}; !slices.Equal(got, want) {
			t.Fatalf("%s = %q after repair, want %q untouched", query, got, want)
		}
	}
	if got := ladoTimestampTriggers(t, db); len(got) != 0 {
		t.Fatalf("timestamp repair triggers on LADO tables: %v", got)
	}
}
