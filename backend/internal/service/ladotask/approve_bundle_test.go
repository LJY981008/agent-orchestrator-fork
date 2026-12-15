package ladotask

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// plannedTask makes a task with a valid pinned plan; the fixture's first
// task is reused when first is set.
func (pf *planFixture) plannedTask(t *testing.T, text string, first bool) (domain.LadoTask, domain.LadoPlanRevision) {
	t.Helper()
	task := pf.task
	if !first {
		task = pf.newTask(t, text)
	}
	pf.task = task
	rev := pf.pinLegacy(t, pf.planFile("issue"))
	if !rev.Valid() {
		t.Fatalf("revision of %s = %+v, want a valid plan", task.ID, rev)
	}
	return task, rev
}

// proposeBundle stores a proposal of revs, one stage per list.
func (pf *planFixture) proposeBundle(t *testing.T, id, session string, stages ...[]domain.LadoPlanRevision) domain.LadoApprovalBundle {
	t.Helper()
	b := domain.LadoApprovalBundle{ID: domain.LadoApprovalBundleID(id), ProjectID: "demo", OrchestratorSessionID: domain.SessionID(session), CreatedAt: pf.now}
	for stage, revs := range stages {
		for _, rev := range revs {
			b.Items = append(b.Items, domain.LadoApprovalBundleItem{
				Position: len(b.Items), TaskID: rev.TaskID, RevisionID: rev.ID, RevisionSHA256: rev.SHA256, Stage: stage + 1,
			})
		}
	}
	event := domain.LadoAuditEvent{At: pf.now, Actor: "orchestrator", Action: domain.LadoBundleAuditProposed, SubjectKind: "approval_bundle", SubjectID: id}
	if _, err := pf.store.InsertLadoApprovalBundle(context.Background(), b, event, nil); err != nil {
		t.Fatalf("InsertLadoApprovalBundle: %v", err)
	}
	return b
}

func bundleItem(pos int, rev domain.LadoPlanRevision, stage int, waits ...domain.LadoTaskID) BundleApprovalItem {
	return BundleApprovalItem{Position: pos, RevisionID: rev.ID, SHA256: rev.SHA256, PolicySHA256: policyA, Stage: stage, WaitsFor: waits}
}

func TestApprovePlansApprovesTheBundleWithOneProof(t *testing.T) {
	pf := newPlanFixture(t)
	ctx := context.Background()
	a, revA := pf.plannedTask(t, "", true)
	b, revB := pf.plannedTask(t, "Add the audit table", false)
	d, revD := pf.plannedTask(t, "Add the export button", false)
	pf.proposeBundle(t, "bundle-1", "orch-1", []domain.LadoPlanRevision{revA, revB}, []domain.LadoPlanRevision{revD})

	proof := pf.proof("bundle-1")
	proof.Action = domain.LadoPresenceBundleApprove
	results, err := pf.svc.ApprovePlans(ctx, "bundle-1", "demo", []BundleApprovalItem{
		bundleItem(0, revA, 1), bundleItem(1, revB, 1), bundleItem(2, revD, 2, a.ID, b.ID),
	}, proof)
	if err != nil {
		t.Fatalf("ApprovePlans: %v", err)
	}
	if len(results) != 3 || results[2].TaskID != d.ID || !slices.Equal(results[2].WaitsFor, []domain.LadoTaskID{a.ID, b.ID}) {
		t.Fatalf("results = %+v", results)
	}
	for _, task := range []domain.LadoTaskID{a.ID, b.ID, d.ID} {
		if state := pf.latestOf(t, task).State(); state != domain.LadoTaskQueued {
			t.Errorf("%s state = %q, want queued", task, state)
		}
	}
	events := pf.approvalEvents(t)
	if len(events) != 3 {
		t.Fatalf("plan.approved events = %d, want 3", len(events))
	}
	for i, ev := range events {
		if ev["bundle"] != "bundle-1" || ev["stage"] != []float64{1, 1, 2}[i] || ev["task"] != string(results[i].TaskID) {
			t.Errorf("event %d = %v, want bundle-1 and its stage", i, ev)
		}
	}
	if bundles := pf.auditPayloads(t, domain.LadoBundleAuditApproved); len(bundles) != 1 || bundles[0]["bundle"] != "bundle-1" {
		t.Fatalf("plan.bundle_approved events = %v", bundles)
	}
	if n := pf.count(t, "lado_presence_proofs"); n != 3 {
		t.Fatalf("proofs = %d, want one per approval", n)
	}
	waits, err := pf.store.LadoValidApprovalWaits(ctx, d.ID)
	if err != nil || !slices.Equal(waits, []domain.LadoTaskID{a.ID, b.ID}) {
		t.Fatalf("waits of D = %v, %v", waits, err)
	}
	if broken, err := pf.store.VerifyLadoAuditChain(ctx); err != nil || broken != 0 {
		t.Fatalf("audit chain = (%d, %v)", broken, err)
	}

	// The proof is used, and the bundle decided.
	if _, err := pf.svc.ApprovePlans(ctx, "bundle-1", "demo", []BundleApprovalItem{bundleItem(0, revA, 1)}, proof); err == nil {
		t.Fatal("approving the bundle again was accepted")
	}
}

func TestApprovePlansKeepsNothingWhenAnItemFails(t *testing.T) {
	pf := newPlanFixture(t)
	ctx := context.Background()
	a, revA := pf.plannedTask(t, "", true)
	b, revB := pf.plannedTask(t, "Add the audit table", false)
	pf.proposeBundle(t, "bundle-1", "orch-1", []domain.LadoPlanRevision{revA}, []domain.LadoPlanRevision{revB})
	// B gets a newer revision after the proposal.
	pf.task = b
	pf.now = pf.now.Add(time.Minute)
	pf.writePlan(strings.Replace(pf.planFile("issue"), "risk: low", "risk: high", 1), domain.ArtifactVersionSourceUser)
	pf.svc.WatchPlans(ctx)

	_, err := pf.svc.ApprovePlans(ctx, "bundle-1", "demo", []BundleApprovalItem{bundleItem(0, revA, 1), bundleItem(1, revB, 2, a.ID)}, pf.proof("bundle-1"))
	if apiCode(err) != "LADO_PLAN_SUPERSEDED" {
		t.Fatalf("ApprovePlans = %v, want LADO_PLAN_SUPERSEDED", err)
	}
	if d := apiDetails(err); d["revisionId"] != string(revB.ID) || d["taskId"] != string(b.ID) {
		t.Fatalf("details = %v, want the failing item", d)
	}
	for _, table := range []string{"lado_plan_approvals", "lado_presence_proofs", "lado_plan_approval_waits", "lado_queue_entries"} {
		if n := pf.count(t, table); n != 0 {
			t.Errorf("%s has %d rows, want none", table, n)
		}
	}
	if state := pf.latestOf(t, a.ID).State(); state != domain.LadoTaskPlanned {
		t.Fatalf("A state = %q, want planned", state)
	}
}

// 묶음 X 가 T1 을 after=[T2] 로 승인한 뒤 묶음 Y 가 T2 를 after=[T1] 로 승인하면
// LADO_BUNDLE_WAIT_CYCLE 로 거절되고 아무것도 남지 않는다.
func TestApprovePlansRefusesAWaitCycleAcrossBundles(t *testing.T) {
	pf := newPlanFixture(t)
	ctx := context.Background()
	t1, rev1 := pf.plannedTask(t, "", true)
	t2, rev2 := pf.plannedTask(t, "Add the audit table", false)
	pf.proposeBundle(t, "bundle-x", "orch-1", []domain.LadoPlanRevision{rev1})
	if _, err := pf.svc.ApprovePlans(ctx, "bundle-x", "demo", []BundleApprovalItem{bundleItem(0, rev1, 1, t2.ID)}, pf.proof("bundle-x")); err != nil {
		t.Fatalf("approve X: %v", err)
	}
	pf.proposeBundle(t, "bundle-y", "orch-2", []domain.LadoPlanRevision{rev2})
	before := map[string]int{}
	for _, table := range []string{"lado_plan_approvals", "lado_presence_proofs", "lado_plan_approval_waits", "lado_queue_entries", "lado_audit_events"} {
		before[table] = pf.count(t, table)
	}
	_, err := pf.svc.ApprovePlans(ctx, "bundle-y", "demo", []BundleApprovalItem{bundleItem(0, rev2, 1, t1.ID)}, pf.proof("bundle-y"))
	if apiCode(err) != domain.LadoBundleWaitCycle {
		t.Fatalf("approve Y = %v, want %s", err, domain.LadoBundleWaitCycle)
	}
	if cycle, _ := apiDetails(err)["cycle"].([]string); !slices.Equal(cycle, []string{string(t2.ID), string(t1.ID), string(t2.ID)}) {
		t.Fatalf("cycle = %v", apiDetails(err)["cycle"])
	}
	for table, n := range before {
		if got := pf.count(t, table); got != n {
			t.Errorf("%s has %d rows, want %d", table, got, n)
		}
	}
}

func TestApprovePlansChecksTheTasksToWaitFor(t *testing.T) {
	pf := newPlanFixture(t)
	ctx := context.Background()
	a, revA := pf.plannedTask(t, "", true)
	pf.proposeBundle(t, "bundle-1", "orch-1", []domain.LadoPlanRevision{revA})
	for name, wait := range map[string]domain.LadoTaskID{"itself": a.ID, "unknown": "lado-task-nope"} {
		_, err := pf.svc.ApprovePlans(ctx, "bundle-1", "demo", []BundleApprovalItem{bundleItem(0, revA, 1, wait)}, pf.proof("bundle-1"))
		if apiCode(err) != domain.LadoBundleWaitTaskInvalid {
			t.Errorf("waiting for %s = %v, want %s", name, err, domain.LadoBundleWaitTaskInvalid)
		}
	}
	if _, err := pf.svc.ApprovePlans(ctx, "bundle-1", "other", []BundleApprovalItem{bundleItem(0, revA, 1)}, pf.proof("bundle-1")); apiCode(err) != domain.LadoBundleInvalid {
		t.Errorf("another project = %v", err)
	}
	if _, err := pf.svc.ApprovePlans(ctx, "bundle-1", "demo", nil, pf.proof("bundle-1")); apiCode(err) != domain.LadoBundleEmpty {
		t.Errorf("no item = %v", err)
	}
	if n := pf.count(t, "lado_plan_approvals"); n != 0 {
		t.Fatalf("approvals = %d, want none", n)
	}
}
