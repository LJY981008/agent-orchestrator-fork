package ladoqueue

import (
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

const predecessorRef domain.IssueID = "github:acme/app#11"

// predecessor is task-0, which the fixture's approval waits for, in state:
// running (its PR open), completed (merged), cancelled, closed (its issue
// closed without a merge) or failed (its worker ended without a PR).
func predecessor(state string) domain.LadoTask {
	task := domain.LadoTask{
		ID: "task-0", ProjectID: "proj-1", IssueRef: predecessorRef, Agent: "claude-code",
		Issue: domain.LadoObservedIssue{Title: "Earlier", State: domain.IssueOpen},
		Plan: domain.LadoTaskPlan{
			Latest:   domain.LadoPlanRevision{ID: "rev-0", TaskID: "task-0", Number: 1, SHA256: strings.Repeat("0", 64)},
			Approval: domain.LadoPlanApproval{ID: "approval-0", RevisionID: "rev-0", TaskID: "task-0", SHA256: strings.Repeat("0", 64)},
		},
		Execution: domain.LadoExecution{SessionID: "sess-0", TaskID: "task-0", PlanApprovalID: "approval-0",
			PR: domain.LadoExecutionPR{URL: "https://github.com/acme/app/pull/5", Number: 5}},
	}
	switch state {
	case "completed":
		task.Execution.PR.Merged = true
	case "cancelled":
		task.CancelledAt = t0.Add(-time.Hour)
	case "closed":
		task.Issue.State = domain.IssueDone
		task.Execution = domain.LadoExecution{}
	case "failed":
		task.Execution.PR = domain.LadoExecutionPR{}
		task.Execution.SessionTerminated = true
	}
	return task
}

// waitingFixture has the fixture's task approved to wait for task-0.
func waitingFixture(t *testing.T, state string) *fixture {
	t.Helper()
	f := newFixture(t)
	f.store.approvalWaits = map[domain.LadoPlanApprovalID][]domain.LadoTaskID{"approval-1": {"task-0"}}
	f.store.setTask(predecessor(state))
	f.store.add(testEntry("entry-1", t0.Add(-10*time.Minute)))
	return f
}

// 2단계 항목은 1단계 작업이 completed 가 되기 전에는 waiting(predecessors)이고
// Spawn 이 불리지 않으며 attempt 수가 늘지 않고, completed 가 된 다음 패스에서
// Spawn 된다.
func TestAnEntryWaitsUntilItsPredecessorsMerged(t *testing.T) {
	f := waitingFixture(t, "running")
	if state := predecessor("running").State(); state == domain.LadoTaskCompleted {
		t.Fatalf("the running predecessor reads %q", state)
	}
	f.tick(t, t0)
	e := f.store.entry("entry-1")
	if e.State(t0) != domain.LadoQueueWaiting || e.WaitingReason != domain.LadoWaitingPredecessors ||
		e.WaitingDetail != string(predecessorRef) || e.AttemptCount != 0 || e.LeaseToken != "" {
		t.Fatalf("entry = %+v, want waiting for %s without an attempt", e, predecessorRef)
	}
	if !e.NextAttemptAt.Equal(t0.Add(defaultInterval)) {
		t.Fatalf("next attempt = %v, want the next pass", e.NextAttemptAt)
	}
	// Waiting starts nothing and reads nothing of the issue or the rules.
	if spawned := f.sessions.spawned(); len(spawned) != 0 {
		t.Fatalf("spawned %v while the predecessor runs", spawned)
	}
	if f.tasks.checks != 0 {
		t.Fatalf("read the issue %d times while waiting", f.tasks.checks)
	}
	// A second pass while it still runs: still no attempt spent.
	f.tick(t, t0.Add(defaultInterval))
	if e := f.store.entry("entry-1"); e.AttemptCount != 0 || e.WaitingReason != domain.LadoWaitingPredecessors {
		t.Fatalf("entry after a second pass = %+v", e)
	}

	f.store.setTask(predecessor("completed"))
	f.tick(t, t0.Add(2*defaultInterval))
	if spawned := f.sessions.spawned(); len(spawned) != 1 {
		t.Fatalf("spawned %d workers after the predecessor merged, want 1", len(spawned))
	}
	if e := f.store.entry("entry-1"); e.State(t0.Add(2*defaultInterval)) != domain.LadoQueueDispatched || e.AttemptCount != 1 {
		t.Fatalf("entry after the merge = %+v, want dispatched on its first attempt", e)
	}
	if notices := f.store.queuedNotices(); len(notices) != 0 {
		t.Fatalf("notices = %v, want none", notices)
	}
}

// 선행 작업이 cancelled·closed_unmerged·failed 이면 뒤 작업 큐 항목은
// review_required(predecessor_failed)가 되고 알림 outbox 에
// predecessor_failed:<entry id> 행이 하나 생긴다.
func TestAFailedPredecessorSendsTheEntryToReview(t *testing.T) {
	for _, state := range []string{"cancelled", "closed", "failed"} {
		t.Run(state, func(t *testing.T) {
			f := waitingFixture(t, state)
			f.tick(t, t0)
			e := f.store.entry("entry-1")
			if e.State(t0) != domain.LadoQueueReviewRequired || e.ReviewRequiredReason != domain.LadoReviewPredecessorFailed {
				t.Fatalf("entry = %+v, want review_required(predecessor_failed)", e)
			}
			if spawned := f.sessions.spawned(); len(spawned) != 0 {
				t.Fatalf("spawned %v", spawned)
			}
			notices := f.store.queuedNotices()
			if len(notices) != 1 || notices[0].Key != "predecessor_failed:entry-1" || notices[0].ProjectID != "proj-1" ||
				notices[0].Text != domain.LadoNoticePredecessorFailedIn(domain.LadoResponseLanguageKorean, 12, predecessorRef) {
				t.Fatalf("notices = %+v", notices)
			}
			// The entry is settled: another pass claims nothing and adds no notice.
			f.tick(t, t0.Add(time.Minute))
			if notices := f.store.queuedNotices(); len(notices) != 1 {
				t.Fatalf("notices after another pass = %d, want 1", len(notices))
			}
		})
	}
}

// 저장소에 순환 대기가 있으면 큐 항목은 review_required(wait_cycle)가 된다.
func TestAWaitCycleSendsTheEntryToReview(t *testing.T) {
	f := waitingFixture(t, "running")
	// task-0's own approval waits for task-1.
	f.store.approvalWaits["approval-0"] = []domain.LadoTaskID{"task-1"}
	f.tick(t, t0)
	e := f.store.entry("entry-1")
	if e.State(t0) != domain.LadoQueueReviewRequired || e.ReviewRequiredReason != domain.LadoReviewWaitCycle {
		t.Fatalf("entry = %+v, want review_required(wait_cycle)", e)
	}
	if notices := f.store.queuedNotices(); len(notices) != 1 || notices[0].Key != "wait_cycle:entry-1" {
		t.Fatalf("notices = %+v", notices)
	}
}

// An approval that waits for nothing dispatches as before.
func TestAnEntryWithoutWaitsDispatchesAsBefore(t *testing.T) {
	f := newFixture(t)
	f.store.setTask(predecessor("cancelled"))
	f.store.add(testEntry("entry-1", t0.Add(-10*time.Minute)))
	f.tick(t, t0)
	if spawned := f.sessions.spawned(); len(spawned) != 1 {
		t.Fatalf("spawned %d, want 1", len(spawned))
	}
}

// An earlier queued entry that waits for this task to merge does not hold
// this task's paths back: they would wait for each other.
func TestAnEarlierEntryWaitingForThisTaskHoldsNoPaths(t *testing.T) {
	f := newFixture(t)
	// task-0 was approved earlier, touches the same paths and waits for
	// task-1.
	f.store.setTask(predecessor("running"))
	f.store.approvalWaits = map[domain.LadoPlanApprovalID][]domain.LadoTaskID{"approval-0": {"task-1"}}
	f.store.queuedOverlaps = []domain.LadoLiveRunTask{{TaskID: "task-0", ProjectID: "proj-1", IssueRef: predecessorRef, PlanRevisionID: "rev-0"}}
	f.tasks.revisionPaths = map[domain.LadoPlanRevisionID][]string{"rev-0": {"backend/**"}}
	f.tasks.input.PlanText = strings.Replace(testPlanText, "base_ref: main\n", "base_ref: main\naffected_paths:\n  - backend/**\n", 1)
	f.store.add(testEntry("entry-1", t0.Add(-10*time.Minute)))
	f.tick(t, t0)
	if spawned := f.sessions.spawned(); len(spawned) != 1 {
		t.Fatalf("spawned %d, want 1: %+v", len(spawned), f.store.entry("entry-1"))
	}

	// Without that wait, the earlier entry holds the paths as before.
	g := newFixture(t)
	g.store.setTask(predecessor("running"))
	g.store.queuedOverlaps = f.store.queuedOverlaps
	g.tasks.revisionPaths = f.tasks.revisionPaths
	g.tasks.input.PlanText = f.tasks.input.PlanText
	g.store.add(testEntry("entry-1", t0.Add(-10*time.Minute)))
	g.tick(t, t0)
	if e := g.store.entry("entry-1"); e.WaitingReason != domain.LadoWaitingPathsOverlap {
		t.Fatalf("entry = %+v, want it waiting for the overlap", e)
	}
}
