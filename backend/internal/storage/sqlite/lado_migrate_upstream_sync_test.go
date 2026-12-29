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
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/pressly/goose/v3"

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

// The upstream syncs to 95c23fa (issue #214) and ba67de7 (issue #251). A
// fork database stands at the fork's main before one: before #214
// (c517a60b4a) upstream's migrations through 20261208081618535 and the LADO
// track through 0042, before #251 (83a3dfe598) through 20261216135312664 and
// 0047.

// syncedMigrations95c23fa lists the upstream migrations that sync brought in.
// Two are numbered below the fork database's newest version, so goose applies
// them only because the open allows missing versions.
var syncedMigrations95c23fa = []string{
	"20261107222615402_session_transfers.sql",
	"20261202090404360_pr_detail_cdc.sql",
	"20261208094931183_session_owner.sql",
	"20261208095001276_report_target_session.sql",
	"20261208165929682_queued_turn_provider_switch.sql",
	"20261208193803682_usage_bindings_cdc_state_guard.sql",
	"20261209221500000_app_settings_claude_in_chrome.sql",
	"20261210073958715_default_worker_terminate_on_pr_merge.sql",
	"20261210221132980_session_subagents.sql",
	"20261213094616272_automation_owner.sql",
	"20261213124755171_conversation_settings_cdc.sql",
	"20261213153049918_report_delivered_turn.sql",
	"20261213211941578_pr_comment_location_cdc.sql",
	"20261213213340892_pr_check_url_cdc.sql",
	"20261214200000000_project_repos_columns.sql",
	"20261214200100000_orchestrator_identity_columns.sql",
	"20261214200200000_orchestrator_wake_filter.sql",
	"20261214200300000_orchestrator_watch_conditions.sql",
	"20261214200400000_worker_silent_stops.sql",
	"20261214200500000_orchestrator_routine_runs.sql",
	"20261214200600000_orchestrator_routine_missed.sql",
	"20261215065337461_reviewer_workspace_checkout.sql",
	"20261215102110633_orchestrator_wake_outcomes.sql",
	"20261216132855659_retire_browser_approval_notifications.sql",
	"20261216135312664_session_engaged_at.sql",
}

// syncedMigrationsBa67de7 lists the upstream migrations the sync to ba67de7
// brought in. The two session_reads ones are numbered below the fork
// database's newest version.
var syncedMigrationsBa67de7 = []string{
	"20261215114559574_session_reads.sql",
	"20261215125113438_session_reads_cdc.sql",
	"20261217141834809_orchestrator_digest_item_detail.sql",
	"20261217160000000_orchestrator_blocked_reports.sql",
	"20261217205044000_read_resolved_notifications.sql",
	"20261218190633118_agent_accounts_opencode.sql",
	"20261219043000000_conversation_replaced_approval_mode.sql",
	"20261219163000000_turn_finished_notifications.sql",
	"20261219170000000_notifications_revamp.sql",
	"20261219190000000_orchestrator_notifications.sql",
	"20261219200000000_pr_facts_covering_indexes.sql",
	"20261219210000000_drop_bots.sql",
	"20261220024236444_conversation_turn_model.sql",
	"20261220092013000_session_started_by_user.sql",
	"20261220140754261_orchestrator_pr_watches.sql",
	"20261220211156101_conversation_message_delta_cdc.sql",
	"20261220215437495_review_surface_and_config_cdc.sql",
	"20261221090000000_standalone_default.sql",
	"20261221150535087_session_cloud_origin.sql",
	"20261222063955221_orchestrator_prompt_launches.sql",
	"20261222090000782_bot_mentions.sql",
	"20261223095155257_allow_perplexity_harness.sql",
	"20261223150657288_session_search_stamp_indexes.sql",
	"20261223155716666_session_browser_temporary.sql",
	"20261224060000000_allow_freebuff_harness.sql",
	"20261224100449762_switch_continue_outcomes.sql",
	"20261224165821249_orchestrator_open_wakes.sql",
	"20261224171214639_follow_up_turns.sql",
	"20261224200401603_transition_message_sender_name.sql",
	"20261225053208824_artifact_versions_by_artifact_id.sql",
	"20261225195901742_session_folders.sql",
	"20261225210433599_project_default_colors.sql",
	"20261226075709114_follow_up_requested_by.sql",
	"20261226145254391_message_sender_host.sql",
	"20261227111242049_usage_limit_verification.sql",
}

// forkSync is the fork's main before one upstream sync.
type forkSync struct {
	name            string
	synced          []string
	upstreamVersion int64
	ladoVersion     int64
	// notifications are the kinds the fork's sessions wrote; retired is the
	// one of them the sync deletes.
	notifications []string
	retired       string
	// archivesLiveWorkers: the sync's migration turns on archiving for live
	// workers.
	archivesLiveWorkers bool
}

var forkSyncs = []forkSync{
	{
		name: "before #214", synced: syncedMigrations95c23fa, upstreamVersion: 20261208081618535, ladoVersion: 42,
		notifications: []string{"needs_input", "ready_to_merge", "pr_merged", "pr_closed_unmerged",
			"review_completed", "review_changes_requested", "browser_approval"},
		retired: "browser_approval", archivesLiveWorkers: true,
	},
	{
		name: "before #251", synced: syncedMigrationsBa67de7, upstreamVersion: 20261216135312664, ladoVersion: 47,
		notifications: []string{"needs_input", "ready_to_merge", "pr_merged", "pr_closed_unmerged",
			"review_completed", "review_changes_requested", "orchestrator_message"},
	},
}

func migrationVersion(t *testing.T, name string) int64 {
	t.Helper()
	version, err := goose.NumericComponent(name)
	if err != nil {
		t.Fatalf("version of %s: %v", name, err)
	}
	return version
}

// upgradeToForkMain applies to db, which stands at an earlier upstream
// migration, the upstream migrations the fork's main had before the sync.
func upgradeToForkMain(t *testing.T, db *sql.DB, sync forkSync) {
	t.Helper()
	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}
	forkMain := fstest.MapFS{}
	left := slices.Clone(sync.synced)
	for _, entry := range entries {
		if i := slices.Index(left, entry.Name()); i >= 0 {
			left = slices.Delete(left, i, i+1)
			continue
		}
		if migrationVersion(t, entry.Name()) > sync.upstreamVersion {
			continue // A later sync's migration.
		}
		data, err := fs.ReadFile(migrationsFS, "migrations/"+entry.Name())
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		forkMain[entry.Name()] = &fstest.MapFile{Data: data}
	}
	if len(left) != 0 {
		t.Fatalf("migrations of the sync are not embedded: %v", left)
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, forkMain, goose.WithLogger(goose.NopLogger()))
	if err != nil {
		t.Fatalf("create the fork main provider: %v", err)
	}
	if _, err := provider.Up(context.Background()); err != nil {
		t.Fatalf("migrate to the fork's main: %v", err)
	}
	if got := appliedVersion(t, db, "goose_db_version"); got != sync.upstreamVersion {
		t.Fatalf("fork main database at %d, want %d", got, sync.upstreamVersion)
	}
}

// wantSyncedDatabase fails unless db has every migration of the syncs and of
// the LADO track recorded exactly once.
func wantSyncedDatabase(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, sync := range forkSyncs {
		for _, name := range sync.synced {
			if got := historyRows(t, db, migrationVersion(t, name)); got != 1 {
				t.Errorf("%d history rows of %s, want 1", got, name)
			}
		}
	}
	upstream, err := expectedMigrationVersion()
	if err != nil {
		t.Fatalf("expected migration version: %v", err)
	}
	if got := appliedVersion(t, db, "goose_db_version"); got != upstream {
		t.Errorf("goose_db_version = %d, want %d", got, upstream)
	}
	lado, err := fs.ReadDir(ladoMigrationsFS, "migrations_lado")
	if err != nil {
		t.Fatalf("read LADO migrations: %v", err)
	}
	newestLado := migrationVersion(t, lado[len(lado)-1].Name())
	if newestLado < forkSyncs[len(forkSyncs)-1].ladoVersion {
		t.Fatalf("newest LADO migration %d is below the last sync's %d", newestLado, forkSyncs[len(forkSyncs)-1].ladoVersion)
	}
	for version := range newestLado + 1 {
		var rows int
		if err := db.QueryRow(`SELECT COUNT(*) FROM lado_goose_db_version WHERE version_id = ? AND is_applied = 1`, version).Scan(&rows); err != nil || rows != 1 {
			t.Errorf("%d LADO history rows of %d (err %v), want 1", rows, version, err)
		}
	}
	// One object of the first, a middle and the last of them, so a history row
	// without its schema fails too.
	for table, column := range map[string]string{
		"sessions":     "engaged_at",
		"app_settings": "archive_on_merge",
	} {
		if !slices.Contains(tableColumns(t, db, table), column) {
			t.Errorf("%s.%s missing after the sync", table, column)
		}
	}
	for _, table := range []string{"session_transfers", "session_reads", "orchestrator_follow_ups", "session_artifact_versions", "session_folders"} {
		if !tableExists(t, db, table) {
			t.Errorf("%s missing after the sync", table)
		}
	}
	for _, table := range []string{"bots", "bot_repos", "session_bot_repos"} {
		if tableExists(t, db, table) {
			t.Errorf("%s left after the sync dropped bots", table)
		}
	}
	if columns := tableColumns(t, db, "sessions"); slices.Contains(columns, "bot_id") || !slices.Contains(columns, "browser_temporary") {
		t.Errorf("sessions columns after the sync: %v", columns)
	}
}

func TestSyncedBuildCreatesANewDatabase(t *testing.T) {
	dir := t.TempDir()
	openAndClose(t, dir)
	db := openLadoInspection(t, dir)
	wantSyncedDatabase(t, db)
	if triggers := querySQLiteNames(t, db, `SELECT name FROM sqlite_master WHERE type = 'trigger' AND name GLOB 'lado_cdc_*'`); len(triggers) != len(ladoCDCTriggers) {
		t.Fatalf("%d LADO change triggers, want %d", len(triggers), len(ladoCDCTriggers))
	}
}

func TestSyncedBuildOpensForkMainDatabase(t *testing.T) {
	for _, sync := range forkSyncs {
		t.Run(sync.name, func(t *testing.T) { testSyncedBuildOpensForkMainDatabase(t, sync) })
	}
}

func testSyncedBuildOpensForkMainDatabase(t *testing.T, sync forkSync) {
	dir := t.TempDir()
	db := openMigratedDatabaseCopyAt(t, dir, 212, pragmas)
	upgradeToForkMain(t, db, sync)
	if err := migrateLado(db); err != nil {
		t.Fatalf("apply the LADO track: %v", err)
	}
	if got := appliedVersion(t, db, ladoVersionTable); got < sync.ladoVersion {
		t.Fatalf("LADO track at %d, want %d", got, sync.ladoVersion)
	}
	mustExec(t, db, `INSERT INTO projects (id, path, registered_at) VALUES ('p', '/p', CURRENT_TIMESTAMP)`)
	mustExec(t, db, `INSERT INTO sessions (id, project_id, num, kind, client_request_id, created_at, updated_at, activity_last_at)
		VALUES ('session', 'p', 1, 'worker', 'lado:exec-entry-1', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)
	insertLadoExecutionFixture(t, db)
	insertLadoVerifyRow(t, db, "lado_verifications")
	// A notification of each kind the fork's sessions wrote, among them the
	// kind the sync retires.
	for i, kind := range sync.notifications {
		mustExec(t, db, `INSERT INTO notifications (id, session_id, project_id, pr_url, type, title, body, status, created_at)
			VALUES (?, 'session', 'p', ?, ?, '제목', '본문', 'read', CURRENT_TIMESTAMP)`, kind, "https://example.com/"+strconv.Itoa(i), kind)
	}
	st := sqlitestore.NewStore(db, db)
	for i := range forkAuditEvents {
		if _, err := st.AppendLadoAuditEvent(context.Background(), domain.LadoAuditEvent{
			At: time.Date(2026, 12, 21, 8, i, 0, 0, time.UTC), Actor: "human", Action: "plan.approve",
			SubjectKind: "task", SubjectID: "task", Payload: []byte(`{"n":` + strconv.Itoa(i) + `}`),
		}); err != nil {
			t.Fatalf("append fork audit event: %v", err)
		}
	}
	const keptNotifications = `SELECT id || quote(session_id) || quote(project_id) || quote(pr_url) || quote(type) || quote(title) ||
		quote(body) || quote(status) || quote(resolved_at) || quote(dismissed_at) || quote(source_key)
		FROM notifications WHERE type <> ? ORDER BY id`
	notificationsBefore := querySQLiteNames(t, db, keptNotifications, sync.retired)
	ladoBefore := ladoDump(t, db)
	ladoVersionsBefore := querySQLiteNames(t, db, `SELECT version_id || ',' || is_applied FROM lado_goose_db_version ORDER BY id`)
	if err := db.Close(); err != nil {
		t.Fatalf("close fork database: %v", err)
	}

	for open := range 2 {
		repaired := make(chan struct{})
		st, err := openWithTimestampOptions(dir, timestampOpenOptions{fenceBudget: time.Minute, repairDone: repaired})
		if err != nil {
			t.Fatalf("open %d of the fork main database: %v", open+1, err)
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

	db = openLadoInspection(t, dir)
	wantSyncedDatabase(t, db)
	if got := querySQLiteNames(t, db, `SELECT version_id || ',' || is_applied FROM lado_goose_db_version ORDER BY id`); !slices.Equal(got, ladoVersionsBefore) {
		t.Fatalf("lado_goose_db_version changed:\n  before %v\n  after  %v", ladoVersionsBefore, got)
	}
	if after := ladoDump(t, db); !slices.Equal(after, ladoBefore) {
		t.Fatalf("LADO rows changed:\n  before %q\n  after  %q", ladoBefore, after)
	}
	if got := querySQLiteNames(t, db, `SELECT name FROM sqlite_master WHERE type = 'trigger' AND name GLOB 'lado_cdc_*'`); len(got) != len(ladoCDCTriggers) {
		t.Fatalf("%d LADO change triggers after the upgrade, want %d", len(got), len(ladoCDCTriggers))
	}

	// The syncs rebuild the notification table: only the retired kind goes.
	if after := querySQLiteNames(t, db, keptNotifications, sync.retired); len(after) != len(sync.notifications)-min(len(sync.retired), 1) || !slices.Equal(after, notificationsBefore) {
		t.Fatalf("notifications changed:\n  before %q\n  after  %q", notificationsBefore, after)
	}
	if got := querySQLiteNames(t, db, `SELECT id FROM notifications WHERE type = ?`, sync.retired); sync.retired != "" && len(got) != 0 {
		t.Fatalf("%s notifications left: %v", sync.retired, got)
	}
	if !sync.archivesLiveWorkers {
		return
	}
	// It also turns on archiving for live workers, LADO's among them, so the
	// stored value cannot be what keeps a LADO worker open: the lifecycle's
	// check by client request id is.
	if got := querySQLiteNames(t, db, `SELECT terminate_on_pr_merge FROM sessions WHERE id = 'session'`); !slices.Equal(got, []string{"1"}) {
		t.Fatalf("terminate_on_pr_merge = %v, want the sync's migration to have set it", got)
	}
}
