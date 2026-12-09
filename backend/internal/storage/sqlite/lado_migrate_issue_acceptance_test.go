//go:build !race

package sqlite

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// The test file keeps two top-level tests: the sqlite-race CI shards split
// this package's tests by measured time, and every migration test opens a
// whole database (knowledge note sqlite-race-shard-shift).

// ladoPlanApprovalColumns are lado_plan_approvals' columns before 0024.
var ladoPlanApprovalColumns = []string{"id", "revision_id", "task_id", "sha256", "proof_nonce", "approved_at"}

// 0024 adds accepted_issue_snapshot_sha256 to lado_plan_approvals: an
// approval written before it, or one that accepted nothing, reads as empty.
func TestLadoMigrate0024AcceptedIssueSnapshot(t *testing.T) {
	ctx := context.Background()
	db := openLadoDatabase(t, 1)
	if got, want := appliedVersion(t, db, ladoVersionTable), latestLadoMigration(t); got != want || got < 24 {
		t.Fatalf("%s = %d, want %d", ladoVersionTable, got, want)
	}
	provider := ladoMigrationProvider(t, db)
	if _, err := provider.DownTo(ctx, 23); err != nil {
		t.Fatalf("down to 0023: %v", err)
	}
	if got := tableColumns(t, db, "lado_plan_approvals"); !slices.Equal(got, ladoPlanApprovalColumns) {
		t.Fatalf("lado_plan_approvals before 0024 = %v, want %v", got, ladoPlanApprovalColumns)
	}
	insertLadoSnapshotFixture(t, db)

	if _, err := provider.UpByOne(ctx); err != nil {
		t.Fatalf("up to 0024: %v", err)
	}
	if got, want := tableColumns(t, db, "lado_plan_approvals"), append(slices.Clone(ladoPlanApprovalColumns), "accepted_issue_snapshot_sha256"); !slices.Equal(got, want) {
		t.Fatalf("lado_plan_approvals after 0024 = %v, want %v", got, want)
	}
	var accepted string
	if err := db.QueryRow(`SELECT accepted_issue_snapshot_sha256 FROM lado_plan_approvals WHERE id = 'approval'`).Scan(&accepted); err != nil || accepted != "" {
		t.Fatalf("the earlier approval's accepted snapshot = %q, %v; want ''", accepted, err)
	}
	hash := strings.Repeat("b", 64)
	mustExec(t, db, `INSERT INTO lado_presence_proofs (nonce, action, subject_id, expires_at, used_at)
		VALUES ('nonce-2', 'plan.approve', 'revision', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)
	mustExec(t, db, `INSERT INTO lado_plan_approvals (id, revision_id, task_id, sha256, proof_nonce, approved_at, accepted_issue_snapshot_sha256)
		VALUES ('approval-2', 'revision', 'task', ?, 'nonce-2', CURRENT_TIMESTAMP, ?)`, strings.Repeat("a", 64), hash)
	if err := db.QueryRow(`SELECT accepted_issue_snapshot_sha256 FROM lado_plan_approvals WHERE id = 'approval-2'`).Scan(&accepted); err != nil || accepted != hash {
		t.Fatalf("the accepting approval's snapshot = %q, %v; want %s", accepted, err, hash)
	}
	if _, err := db.Exec(`UPDATE lado_plan_approvals SET accepted_issue_snapshot_sha256 = NULL WHERE id = 'approval'`); err == nil {
		t.Fatal("a null accepted snapshot was accepted")
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up to the latest: %v", err)
	}
}

// Down from 0024 drops only the column: the approvals, the rule snapshot
// that refers to one and the earlier migrations' tables stay; going up again reads them as
// having accepted nothing.
func TestLadoMigrate0024StepsKeepApprovals(t *testing.T) {
	ctx := context.Background()
	db := openLadoDatabase(t, 1)
	insertLadoSnapshotFixture(t, db)
	mustExec(t, db, `UPDATE lado_plan_approvals SET accepted_issue_snapshot_sha256 = ? WHERE id = 'approval'`, strings.Repeat("c", 64))
	mustExec(t, db, `INSERT INTO lado_chat_retention (id, enabled, updated_at) VALUES (1, 1, CURRENT_TIMESTAMP)`)

	provider := ladoMigrationProvider(t, db)
	if _, err := provider.DownTo(ctx, 24); err != nil {
		t.Fatalf("down to 0024: %v", err)
	}
	if _, err := provider.Down(ctx); err != nil {
		t.Fatalf("down from 0024: %v", err)
	}
	if got := appliedVersion(t, db, ladoVersionTable); got != 23 {
		t.Fatalf("%s after the down migration = %d, want 23", ladoVersionTable, got)
	}
	if got := tableColumns(t, db, "lado_plan_approvals"); !slices.Equal(got, ladoPlanApprovalColumns) {
		t.Fatalf("lado_plan_approvals after the down migration = %v, want %v", got, ladoPlanApprovalColumns)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_plan_approvals WHERE id = 'approval'`); got != 1 {
		t.Fatalf("approvals after the down migration = %d, want 1", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_policy_snapshots WHERE approval_id = 'approval'`); got != 1 {
		t.Fatalf("rule snapshots after the down migration = %d, want 1", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_chat_retention WHERE enabled = 1`); got != 1 {
		t.Fatalf("0022 settings after the down migration = %d, want 1", got)
	}

	if _, err := provider.UpByOne(ctx); err != nil {
		t.Fatalf("up to 0024: %v", err)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM lado_plan_approvals WHERE id = 'approval' AND accepted_issue_snapshot_sha256 = ''`); got != 1 {
		t.Fatalf("approvals reading as accepting nothing after the round trip = %d, want 1", got)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up to the latest: %v", err)
	}
	if got, want := appliedVersion(t, db, ladoVersionTable), latestLadoMigration(t); got != want {
		t.Fatalf("%s = %d, want %d", ladoVersionTable, got, want)
	}
}
