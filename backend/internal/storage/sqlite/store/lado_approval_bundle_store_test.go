package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var ladoBundleAt = ladoPlanAt.Add(2 * time.Hour)

// seedLadoBundleTasks makes one task per name ("A" → lado-task-A, issue #n
// in order) with one pinned revision each, and returns the revisions.
func seedLadoBundleTasks(t *testing.T, s *sqlite.Store, names ...string) map[string]domain.LadoPlanRevision {
	t.Helper()
	seedProject(t, s, "mer")
	revs := map[string]domain.LadoPlanRevision{}
	for i, name := range names {
		task := "lado-task-" + name
		mustCreateLadoTask(t, s, importedLadoTask(task, domain.IssueID(fmt.Sprintf("github:acme/demo#%d", 100+i))))
		mustLadoPlanRequest(t, s, "req-"+name, task, ladoPlanAt)
		revs[name] = mustPin(t, s, ladoRevision("lado-plan-"+name, task, "req-"+name, 1, ladoSHA(byte('a'+i))))
	}
	return revs
}

func ladoBundleEvent(action, subject string) domain.LadoAuditEvent {
	return domain.LadoAuditEvent{At: ladoBundleAt, Actor: "human", Action: action, SubjectKind: "approval_bundle", SubjectID: subject, Payload: json.RawMessage(`{}`)}
}

func mustInsertLadoBundle(t *testing.T, s *sqlite.Store, id, session string, at time.Time, revs map[string]domain.LadoPlanRevision, stages ...[]string) []domain.LadoApprovalBundleID {
	t.Helper()
	b := domain.LadoApprovalBundle{ID: domain.LadoApprovalBundleID(id), ProjectID: "mer", OrchestratorSessionID: domain.SessionID(session), Note: "order", CreatedAt: at}
	for stage, names := range stages {
		for _, name := range names {
			rev := revs[name]
			b.Items = append(b.Items, domain.LadoApprovalBundleItem{
				Position: len(b.Items), TaskID: rev.TaskID, RevisionID: rev.ID, RevisionSHA256: rev.SHA256, Stage: stage + 1,
			})
		}
	}
	replaced, err := s.InsertLadoApprovalBundle(context.Background(), b, ladoBundleEvent(domain.LadoBundleAuditProposed, id),
		func(old domain.LadoApprovalBundleID) domain.LadoAuditEvent {
			return ladoBundleEvent(domain.LadoBundleAuditSuperseded, string(old))
		})
	if err != nil {
		t.Fatalf("InsertLadoApprovalBundle %s: %v", id, err)
	}
	return replaced
}

// ladoBundleApproval is the approval of item position for rev, waiting for
// waits, as the task service makes it.
func ladoBundleApproval(position int, rev domain.LadoPlanRevision, n string, waits ...domain.LadoTaskID) domain.LadoBundleItemApproval {
	snapshot := ladoPolicySnapshot("lado-snapshot-"+n, `{"rules":[]}`, false)
	return domain.LadoBundleItemApproval{
		Position: position,
		Approval: domain.LadoPlanApproval{ID: domain.LadoPlanApprovalID("lado-approval-" + n), RevisionID: rev.ID, TaskID: rev.TaskID, SHA256: rev.SHA256, ApprovedAt: ladoBundleAt},
		Snapshot: *snapshot,
		Entry:    domain.LadoQueueEntry{ID: domain.LadoQueueEntryID("lado-queue-" + n)},
		Event:    ladoApprovalEvent(string(rev.ID)),
		Waits:    waits,
	}
}

func ladoBundleProof(nonce, bundle string) domain.LadoPresenceProof {
	proof := ladoProof(nonce, bundle)
	proof.Action = domain.LadoPresenceBundleApprove
	return proof
}

func ladoBundleTables(t *testing.T, raw *sql.DB) map[string]int {
	t.Helper()
	return countLadoTables(t, raw, "lado_plan_approvals", "lado_presence_proofs", "lado_plan_approval_waits", "lado_queue_entries",
		"lado_policy_snapshots", "lado_audit_events")
}

func TestApproveLadoPlanBundleApprovesEveryItemWithOneProof(t *testing.T) {
	s, raw := openLadoAuditStore(t)
	ctx := context.Background()
	revs := seedLadoBundleTasks(t, s, "A", "B", "D")
	mustInsertLadoBundle(t, s, "bundle-1", "mer-orchestrator-1", ladoBundleAt, revs, []string{"A", "B"}, []string{"D"})

	approvals := []domain.LadoBundleItemApproval{
		ladoBundleApproval(0, revs["A"], "1"),
		ladoBundleApproval(1, revs["B"], "2"),
		ladoBundleApproval(2, revs["D"], "3", "lado-task-A", "lado-task-B"),
	}
	if err := s.ApproveLadoPlanBundle(ctx, "bundle-1", approvals, ladoBundleProof("nonce-1", "bundle-1"), ladoBundleAt,
		ladoBundleEvent(domain.LadoBundleAuditApproved, "bundle-1")); err != nil {
		t.Fatalf("ApproveLadoPlanBundle: %v", err)
	}
	var nonces []string
	for _, name := range []string{"A", "B", "D"} {
		got, err := s.ListLadoPlanApprovals(ctx, domain.LadoTaskID("lado-task-"+name))
		if err != nil || len(got) != 1 {
			t.Fatalf("approvals of %s = %+v, %v", name, got, err)
		}
		nonces = append(nonces, got[0].ProofNonce)
	}
	if want := []string{"nonce-1", "nonce-1#1", "nonce-1#2"}; !slices.Equal(nonces, want) {
		t.Fatalf("proof nonces = %v, want %v", nonces, want)
	}
	waits, err := s.LadoPlanApprovalWaits(ctx, "lado-approval-3")
	if err != nil || !slices.Equal(waits, []domain.LadoTaskID{"lado-task-A", "lado-task-B"}) {
		t.Fatalf("waits of D = %v, %v", waits, err)
	}
	if waits, err := s.LadoValidApprovalWaits(ctx, "lado-task-D"); err != nil || len(waits) != 2 {
		t.Fatalf("valid waits of D = %v, %v", waits, err)
	}
	if waits, err := s.LadoValidApprovalWaits(ctx, "lado-task-A"); err != nil || len(waits) != 0 {
		t.Fatalf("valid waits of A = %v, %v", waits, err)
	}
	b, ok, err := s.LadoApprovalBundle(ctx, "bundle-1")
	if err != nil || !ok || b.State != domain.LadoApprovalBundleApproved || b.ProofNonce != "nonce-1" || !b.DecidedAt.Equal(ladoBundleAt) {
		t.Fatalf("bundle = %+v, %v, %v", b, ok, err)
	}
	for i, item := range b.Items {
		if item.ApprovalID != approvals[i].Approval.ID {
			t.Errorf("item %d approval = %q, want %q", i, item.ApprovalID, approvals[i].Approval.ID)
		}
	}
	counts := ladoBundleTables(t, raw)
	if counts["lado_plan_approvals"] != 3 || counts["lado_presence_proofs"] != 3 || counts["lado_plan_approval_waits"] != 2 ||
		counts["lado_queue_entries"] != 3 || counts["lado_policy_snapshots"] != 3 {
		t.Fatalf("rows = %v", counts)
	}
	// proposed, three plan.approved and the bundle's own.
	if counts["lado_audit_events"] != 5 {
		t.Fatalf("audit events = %d, want 5", counts["lado_audit_events"])
	}
	if broken, err := s.VerifyLadoAuditChain(ctx); err != nil || broken != 0 {
		t.Fatalf("VerifyLadoAuditChain = (%d, %v)", broken, err)
	}

	// The bundle is decided: approving it again is refused.
	if err := s.ApproveLadoPlanBundle(ctx, "bundle-1", approvals[:1], ladoBundleProof("nonce-2", "bundle-1"), ladoBundleAt,
		ladoBundleEvent(domain.LadoBundleAuditApproved, "bundle-1")); !errors.Is(err, domain.ErrLadoBundleNotProposed) {
		t.Fatalf("approving an approved bundle = %v, want ErrLadoBundleNotProposed", err)
	}
}

func TestApproveLadoPlanBundleRefusesAUsedNonce(t *testing.T) {
	s, raw := openLadoAuditStore(t)
	ctx := context.Background()
	revs := seedLadoBundleTasks(t, s, "A", "B")
	mustApproveLadoPlan(t, s, "lado-approval-9", revs["A"], "nonce-1", nil)
	mustInsertLadoBundle(t, s, "bundle-1", "mer-orchestrator-1", ladoBundleAt, revs, []string{"B"})
	before := ladoBundleTables(t, raw)
	err := s.ApproveLadoPlanBundle(ctx, "bundle-1", []domain.LadoBundleItemApproval{ladoBundleApproval(0, revs["B"], "1")},
		ladoBundleProof("nonce-1", "bundle-1"), ladoBundleAt, ladoBundleEvent(domain.LadoBundleAuditApproved, "bundle-1"))
	if !errors.Is(err, domain.ErrLadoPresenceReplayed) {
		t.Fatalf("a used nonce = %v, want ErrLadoPresenceReplayed", err)
	}
	if after := ladoBundleTables(t, raw); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Fatalf("rows changed from %v to %v", before, after)
	}
}

// 항목 하나가 superseded 이면 승인·증명·대기·큐 항목이 하나도 남지 않는다.
func TestApproveLadoPlanBundleKeepsNothingWhenAnItemIsSuperseded(t *testing.T) {
	s, raw := openLadoAuditStore(t)
	ctx := context.Background()
	revs := seedLadoBundleTasks(t, s, "A", "B", "D")
	mustInsertLadoBundle(t, s, "bundle-1", "mer-orchestrator-1", ladoBundleAt, revs, []string{"A", "B"}, []string{"D"})
	// B gets a newer revision after the proposal.
	mustPin(t, s, ladoRevision("lado-plan-B2", "lado-task-B", "req-B", 2, ladoSHA('z')))
	before := ladoBundleTables(t, raw)

	err := s.ApproveLadoPlanBundle(ctx, "bundle-1", []domain.LadoBundleItemApproval{
		ladoBundleApproval(0, revs["A"], "1"),
		ladoBundleApproval(1, revs["B"], "2"),
		ladoBundleApproval(2, revs["D"], "3", "lado-task-A", "lado-task-B"),
	}, ladoBundleProof("nonce-1", "bundle-1"), ladoBundleAt, ladoBundleEvent(domain.LadoBundleAuditApproved, "bundle-1"))
	if !errors.Is(err, domain.ErrLadoPlanSuperseded) {
		t.Fatalf("ApproveLadoPlanBundle = %v, want ErrLadoPlanSuperseded", err)
	}
	if after := ladoBundleTables(t, raw); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Fatalf("rows changed from %v to %v", before, after)
	}
	b, _, _ := s.LadoApprovalBundle(ctx, "bundle-1")
	if b.State != domain.LadoApprovalBundleProposed || b.Items[0].ApprovalID != "" {
		t.Fatalf("bundle after the refusal = %+v", b)
	}
}

// 묶음 X 가 T1 을 after=[T2] 로 승인한 뒤 묶음 Y 가 T2 를 after=[T1] 로 승인하면
// LADO_BUNDLE_WAIT_CYCLE 로 거절되고 아무것도 남지 않는다.
func TestApproveLadoPlanBundleRefusesAWaitCycleAcrossBundles(t *testing.T) {
	s, raw := openLadoAuditStore(t)
	ctx := context.Background()
	revs := seedLadoBundleTasks(t, s, "T1", "T2")
	mustInsertLadoBundle(t, s, "bundle-x", "mer-orchestrator-1", ladoBundleAt, revs, []string{"T1"})
	if err := s.ApproveLadoPlanBundle(ctx, "bundle-x", []domain.LadoBundleItemApproval{ladoBundleApproval(0, revs["T1"], "1", "lado-task-T2")},
		ladoBundleProof("nonce-x", "bundle-x"), ladoBundleAt, ladoBundleEvent(domain.LadoBundleAuditApproved, "bundle-x")); err != nil {
		t.Fatalf("approve X: %v", err)
	}
	mustInsertLadoBundle(t, s, "bundle-y", "mer-orchestrator-2", ladoBundleAt, revs, []string{"T2"})
	before := ladoBundleTables(t, raw)
	err := s.ApproveLadoPlanBundle(ctx, "bundle-y", []domain.LadoBundleItemApproval{ladoBundleApproval(0, revs["T2"], "2", "lado-task-T1")},
		ladoBundleProof("nonce-y", "bundle-y"), ladoBundleAt, ladoBundleEvent(domain.LadoBundleAuditApproved, "bundle-y"))
	if !errors.Is(err, domain.ErrLadoBundleWaitCycle) {
		t.Fatalf("approve Y = %v, want ErrLadoBundleWaitCycle", err)
	}
	if after := ladoBundleTables(t, raw); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Fatalf("rows changed from %v to %v", before, after)
	}
}

func TestInsertLadoApprovalBundleSupersedesTheSessionsOpenProposal(t *testing.T) {
	s, raw := openLadoAuditStore(t)
	ctx := context.Background()
	revs := seedLadoBundleTasks(t, s, "A", "B")
	if replaced := mustInsertLadoBundle(t, s, "bundle-1", "mer-orchestrator-1", ladoBundleAt, revs, []string{"A"}); len(replaced) != 0 {
		t.Fatalf("the first proposal replaced %v", replaced)
	}
	// Another session's proposal is left alone.
	mustInsertLadoBundle(t, s, "bundle-other", "mer-orchestrator-2", ladoBundleAt, revs, []string{"B"})
	replaced := mustInsertLadoBundle(t, s, "bundle-2", "mer-orchestrator-1", ladoBundleAt.Add(time.Minute), revs, []string{"A", "B"})
	if !slices.Equal(replaced, []domain.LadoApprovalBundleID{"bundle-1"}) {
		t.Fatalf("replaced = %v", replaced)
	}
	old, _, _ := s.LadoApprovalBundle(ctx, "bundle-1")
	if old.State != domain.LadoApprovalBundleSuperseded || old.SupersededBy != "bundle-2" || old.DecidedAt.IsZero() {
		t.Fatalf("old proposal = %+v", old)
	}
	other, _, _ := s.LadoApprovalBundle(ctx, "bundle-other")
	if other.State != domain.LadoApprovalBundleProposed {
		t.Fatalf("another session's proposal = %+v", other)
	}
	list, err := s.ListLadoApprovalBundles(ctx, "mer-orchestrator-1", ladoBundleAt.Add(-24*time.Hour))
	if err != nil || len(list) != 1 || list[0].ID != "bundle-2" || list[0].SupersededCount != 1 || len(list[0].Items) != 2 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	var superseded int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM lado_audit_events WHERE action = ? AND subject_id = 'bundle-1'`, domain.LadoBundleAuditSuperseded).Scan(&superseded); err != nil || superseded != 1 {
		t.Fatalf("superseded events = %d, %v", superseded, err)
	}

	// Dismissing closes it once; the list keeps it for the window.
	if ok, err := s.DismissLadoApprovalBundle(ctx, "bundle-2", ladoBundleAt.Add(2*time.Minute), ladoBundleEvent(domain.LadoBundleAuditDismissed, "bundle-2")); err != nil || !ok {
		t.Fatalf("dismiss = %v, %v", ok, err)
	}
	if ok, err := s.DismissLadoApprovalBundle(ctx, "bundle-2", ladoBundleAt.Add(3*time.Minute), ladoBundleEvent(domain.LadoBundleAuditDismissed, "bundle-2")); err != nil || ok {
		t.Fatalf("dismiss again = %v, %v", ok, err)
	}
	if list, _ := s.ListLadoApprovalBundles(ctx, "mer-orchestrator-1", ladoBundleAt); len(list) != 1 || list[0].State != domain.LadoApprovalBundleDismissed {
		t.Fatalf("list after dismissing = %+v", list)
	}
	if list, _ := s.ListLadoApprovalBundles(ctx, "mer-orchestrator-1", ladoBundleAt.Add(time.Hour)); len(list) != 0 {
		t.Fatalf("list past the window = %+v", list)
	}
}
