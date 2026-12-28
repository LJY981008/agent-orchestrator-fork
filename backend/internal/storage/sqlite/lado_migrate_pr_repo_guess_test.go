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

// The PR repository guess migration (#245) adds lado_executions.pr_repo_guess
// after pr_repos_firm. An execution recorded before it keeps its values and
// reads an empty guess; its down migration drops the column and keeps the
// rows, and going up again gives them an empty guess back.
func TestLadoMigratePRRepoGuess(t *testing.T) {
	ctx := context.Background()
	version := ladoMigrationVersion(t, "lado_pr_repo_guess")
	db := openLadoDatabase(t, 1)
	if got := appliedVersion(t, db, ladoVersionTable); got < version {
		t.Fatalf("%s = %d, want at least %d", ladoVersionTable, got, version)
	}
	if got := tableColumns(t, db, "lado_executions"); !hasColumnRun(got, []string{"pr_repos_json", "pr_repos_firm", "pr_repo_guess"}) {
		t.Fatalf("lado_executions columns = %v, want pr_repo_guess after pr_repos_firm", got)
	}

	provider := ladoMigrationProvider(t, db)
	if _, err := provider.DownTo(ctx, version-1); err != nil {
		t.Fatalf("down to %d: %v", version-1, err)
	}
	if slices.Contains(tableColumns(t, db, "lado_executions"), "pr_repo_guess") {
		t.Fatal("pr_repo_guess survived the down migration")
	}
	insertLadoExecutionFixture(t, db)
	mustExec(t, db, `UPDATE lado_executions SET pr_repos_json = '["back","front"]', pr_repos_firm = 1,
		settled_at = CURRENT_TIMESTAMP, settled_pr_url = 'https://github.com/o/back/pull/1', settled_pr_state = 'merged'`)
	type row struct {
		repos, guess, settledURL, settledState string
		firm, attempt                          int
	}
	read := func(when string) row {
		t.Helper()
		var r row
		if err := db.QueryRow(`SELECT pr_repos_json, pr_repos_firm, pr_repo_guess, settled_pr_url, settled_pr_state, attempt
			FROM lado_executions WHERE session_id = 'session'`).Scan(&r.repos, &r.firm, &r.guess, &r.settledURL, &r.settledState, &r.attempt); err != nil {
			t.Fatalf("read the execution %s: %v", when, err)
		}
		return r
	}
	want := row{repos: `["back","front"]`, firm: 1, settledURL: "https://github.com/o/back/pull/1", settledState: "merged", attempt: 1}

	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	if got := read("after the migration"); got != want {
		t.Fatalf("execution after the migration = %+v, want %+v", got, want)
	}

	// A guess is kept, and an empty one is allowed.
	mustExec(t, db, `UPDATE lado_executions SET pr_repo_guess = 'front' WHERE session_id = 'session'`)
	if got := read("with a guess"); got.guess != "front" {
		t.Fatalf("pr_repo_guess = %q, want front", got.guess)
	}
	if _, err := provider.DownTo(ctx, version-1); err != nil {
		t.Fatalf("down again: %v", err)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_executions WHERE session_id = 'session'`); got != 1 {
		t.Fatalf("executions after the down migration = %d, want 1", got)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if got, latest := appliedVersion(t, db, ladoVersionTable), latestLadoMigration(t); got != latest {
		t.Fatalf("%s = %d after migrating up again, want %d", ladoVersionTable, got, latest)
	}
	if got := read("after migrating up again"); got != want {
		t.Fatalf("execution after migrating up again = %+v, want %+v", got, want)
	}
}
