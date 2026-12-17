//go:build !race

package sqlite

import (
	"context"
	"database/sql"
	"slices"
	"testing"
)

// The test file keeps one top-level test: the sqlite-race CI shards split
// this package's tests by measured time, and every migration test opens a
// whole database (knowledge note sqlite-race-shard-shift).

// 0029 (#107) adds the project's review start, defaulting to with_checks,
// and the review start an execution verified under, filling after_checks for
// the executions that verified with a LADO review round. It rebuilds
// lado_execution_reviews with round >= 1 and keeps every row as it was. Its
// down migration drops the two columns and keeps the rebuilt table.
func TestLadoMigrate0029ReviewStart(t *testing.T) {
	ctx := context.Background()
	db := openLadoDatabase(t, 1)
	if got, want := appliedVersion(t, db, ladoVersionTable), latestLadoMigration(t); got != want || got < 29 {
		t.Fatalf("%s = %d, want %d", ladoVersionTable, got, want)
	}
	// A later migration adds columns after these (#106: verdict_seen_at).
	if got := tableColumns(t, db, "lado_execution_reviews"); len(got) < 7 || !slices.Equal(got[:7], []string{
		"review_run_id", "execution_session_id", "head_sha", "round", "created_at", "cancelled_at", "pr_url",
	}) {
		t.Fatalf("lado_execution_reviews columns = %v", got)
	}
	// A later migration adds columns after review_start in
	// lado_project_settings (#186: the orchestrator auto clear).
	for _, table := range []string{"lado_project_settings", "lado_execution_timings"} {
		if got := tableColumns(t, db, table); !slices.Contains(got, "review_start") {
			t.Fatalf("%s columns = %v, want review_start", table, got)
		}
	}
	if got := tableColumns(t, db, "lado_execution_timings"); got[len(got)-1] != "review_start" {
		t.Fatalf("lado_execution_timings columns = %v, want them to end with review_start", got)
	}

	// Build the tables as 0008 to 0028 left them, with rows in them.
	provider := ladoMigrationProvider(t, db)
	if _, err := provider.DownTo(ctx, 7); err != nil {
		t.Fatalf("down to 0007: %v", err)
	}
	if _, err := provider.UpTo(ctx, 28); err != nil {
		t.Fatalf("up to 0028: %v", err)
	}
	insertLadoExecutionFixture(t, db)
	execution := func(session string) {
		mustExec(t, db, `INSERT INTO lado_executions (session_id, task_id, queue_entry_id, plan_revision_id, plan_approval_id, policy_snapshot_id, attempt, started_at, role, part_id)
			VALUES (?, 'task', 'entry', 'revision', 'approval', 'snapshot', 1, CURRENT_TIMESTAMP, 'part', ?)`, session, session)
	}
	execution("plain")
	execution("pending")
	timing := func(session string, verified bool) {
		verifiedAt := sql.NullString{String: "2026-12-15 09:30:00+00:00", Valid: verified}
		mustExec(t, db, `INSERT INTO lado_execution_timings (session_id, pr_url, pr_seen_at, verified_at)
			VALUES (?, 'https://github.com/o/r/pull/1', '2026-12-15 09:00:00+00:00', ?)`, session, verifiedAt)
	}
	timing("session", true) // verified with a review round: after_checks
	timing("plain", true)   // verified without one: ''
	timing("pending", false)
	review := func(id, session string, round int, cancelled, prURL string) {
		mustExec(t, db, `INSERT INTO lado_execution_reviews (review_run_id, execution_session_id, head_sha, round, created_at, cancelled_at, pr_url)
			VALUES (?, ?, ?, ?, '2026-12-15 09:10:00+00:00', NULLIF(?, ''), ?)`, id, session, ladoVerifyHead, round, cancelled, prURL)
	}
	review("review-1", "session", 1, "", "")
	review("review-2", "session", 2, "2026-12-15 09:40:00+00:00", "https://github.com/o/r/pull/1")
	review("review-3", "session", 3, "", "https://github.com/o/r/pull/1")
	review("review-p", "pending", 1, "", "")
	if _, err := db.Exec(`INSERT INTO lado_execution_reviews (review_run_id, execution_session_id, head_sha, round, created_at)
		VALUES ('review-4', 'session', 'h', 4, CURRENT_TIMESTAMP)`); err == nil {
		t.Fatal("0008's table accepted round 4")
	}
	mustExec(t, db, `INSERT INTO lado_project_settings (project_id, lado_mode, updated_at) VALUES ('p', 1, CURRENT_TIMESTAMP)`)
	type reviewRow struct {
		id, session, head  string
		round              int
		created, cancelled sql.NullString
		prURL              string
	}
	reviews := func() []reviewRow {
		t.Helper()
		rows, err := db.Query(`SELECT review_run_id, execution_session_id, head_sha, round, CAST(created_at AS TEXT), CAST(cancelled_at AS TEXT), pr_url
			FROM lado_execution_reviews ORDER BY review_run_id`)
		if err != nil {
			t.Fatalf("read reviews: %v", err)
		}
		defer rows.Close()
		var got []reviewRow
		for rows.Next() {
			var r reviewRow
			if err := rows.Scan(&r.id, &r.session, &r.head, &r.round, &r.created, &r.cancelled, &r.prURL); err != nil {
				t.Fatalf("scan review: %v", err)
			}
			got = append(got, r)
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("read reviews: %v", err)
		}
		return got
	}
	before := reviews()
	if len(before) != 4 {
		t.Fatalf("reviews before 0029 = %+v", before)
	}

	if _, err := provider.UpTo(ctx, 29); err != nil {
		t.Fatalf("up to 0029: %v", err)
	}
	if after := reviews(); !slices.Equal(after, before) {
		t.Fatalf("reviews after 0029 = %+v\nwant %+v", after, before)
	}
	var start string
	if err := db.QueryRow(`SELECT review_start FROM lado_project_settings WHERE project_id = 'p'`).Scan(&start); err != nil || start != "with_checks" {
		t.Fatalf("existing settings review_start = %q (%v), want with_checks", start, err)
	}
	for session, want := range map[string]string{"session": "after_checks", "plain": "", "pending": ""} {
		if err := db.QueryRow(`SELECT review_start FROM lado_execution_timings WHERE session_id = ?`, session).Scan(&start); err != nil || start != want {
			t.Errorf("timings review_start of %s = %q (%v), want %q", session, start, err, want)
		}
	}
	mustExec(t, db, `INSERT INTO lado_project_settings (project_id, lado_mode, updated_at) VALUES ('q', 0, CURRENT_TIMESTAMP)`)
	if err := db.QueryRow(`SELECT review_start FROM lado_project_settings WHERE project_id = 'q'`).Scan(&start); err != nil || start != "with_checks" {
		t.Fatalf("new settings review_start = %q (%v), want with_checks", start, err)
	}
	review("review-4", "session", 4, "", "")
	review("review-10", "session", 10, "", "")
	for name, query := range map[string]string{
		"round 0":                  `INSERT INTO lado_execution_reviews (review_run_id, execution_session_id, head_sha, round, created_at) VALUES ('r0', 'session', 'h', 0, CURRENT_TIMESTAMP)`,
		"a review of no execution": `INSERT INTO lado_execution_reviews (review_run_id, execution_session_id, head_sha, round, created_at) VALUES ('rx', 'missing', 'h', 1, CURRENT_TIMESTAMP)`,
		"an empty run":             `INSERT INTO lado_execution_reviews (review_run_id, execution_session_id, head_sha, round, created_at) VALUES ('', 'session', 'h', 1, CURRENT_TIMESTAMP)`,
		"a second run id":          `INSERT INTO lado_execution_reviews (review_run_id, execution_session_id, head_sha, round, created_at) VALUES ('review-1', 'session', 'h', 5, CURRENT_TIMESTAMP)`,
		"an unknown project start": `UPDATE lado_project_settings SET review_start = 'later'`,
		"an empty project start":   `UPDATE lado_project_settings SET review_start = ''`,
		"an unknown timing start":  `UPDATE lado_execution_timings SET review_start = 'later'`,
	} {
		if _, err := db.Exec(query); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}

	// Down keeps the rebuilt table and its rounds, and drops the columns.
	if _, err := provider.DownTo(ctx, 28); err != nil {
		t.Fatalf("down to 0028: %v", err)
	}
	for _, table := range []string{"lado_project_settings", "lado_execution_timings"} {
		if slices.Contains(tableColumns(t, db, table), "review_start") {
			t.Fatalf("%s kept review_start after the down migration", table)
		}
	}
	if got := len(reviews()); got != 6 {
		t.Fatalf("reviews after the down migration = %d, want 6", got)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if got, want := appliedVersion(t, db, ladoVersionTable), latestLadoMigration(t); got != want {
		t.Fatalf("%s after up again = %d, want %d", ladoVersionTable, got, want)
	}
}
