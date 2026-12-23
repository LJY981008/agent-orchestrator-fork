package ladoskillproposal

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

func TestUnconfirmedIssueWaitsForItsIssue(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.updateSignals()
	p := h.pendingNoteProposal("p1", 1, 2)
	h.tasks.unconfirmed = true

	if _, err := h.svc.Approve(ctx, testProject, p.ID, false); err == nil {
		t.Fatal("Approve of an unconfirmed issue returned no error")
	}
	got := h.store.proposal(t, p.ID)
	if got.State != domain.LadoSkillProposalApproved || got.FilingState != domain.LadoSkillProposalUnconfirmed || got.TaskID != "filed-1" || got.IssueRef != "" {
		t.Fatalf("proposal = %+v, want approved/unconfirmed on filed-1", got)
	}
	for i := 0; i < 10; i++ {
		h.svc.tick(ctx)
	}
	if got := h.store.proposal(t, p.ID); got.PlanAttempts != 0 || !got.PlanRequestedAt.IsZero() || h.tasks.planCount() != 0 {
		t.Fatalf("plan requested before the issue: attempts %d calls %d", got.PlanAttempts, h.tasks.planCount())
	}

	h.store.putTask(domain.LadoTask{ID: "filed-1", ProjectID: testProject, IssueRef: "github:acme/demo#101"})
	h.svc.tick(ctx)
	got = h.store.proposal(t, p.ID)
	if got.FilingState != domain.LadoSkillProposalFiled || got.IssueRef != "github:acme/demo#101" || got.PlanAttempts != 1 || got.PlanRequestedAt.IsZero() {
		t.Fatalf("proposal = %+v, want filed with its plan requested", got)
	}
	h.svc.tick(ctx)
	if h.tasks.planCount() != 1 || h.tasks.createCount() != 1 {
		t.Fatalf("plans %d creates %d, want 1 each", h.tasks.planCount(), h.tasks.createCount())
	}
}

func TestUnconfirmedTaskRemovedIsInterrupted(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.updateSignals()
	p := h.pendingNoteProposal("p1", 1, 2)
	h.tasks.unconfirmed = true
	_, _ = h.svc.Approve(ctx, testProject, p.ID, false)

	h.store.removeTask("filed-1")
	h.svc.tick(ctx)
	got := h.store.proposal(t, p.ID)
	if got.State != domain.LadoSkillProposalApproved || got.FilingState != domain.LadoSkillProposalInterrupted || got.TaskID != "" {
		t.Fatalf("proposal = %+v, want approved/interrupted without a task", got)
	}
	if h.tasks.planCount() != 0 {
		t.Fatalf("plans = %d, want 0", h.tasks.planCount())
	}
}

func TestPlanTheDeveloperRequestedIsRecordedWithoutACall(t *testing.T) {
	h := newHarness(t)
	h.updateSignals()
	p := h.pendingNoteProposal("p1", 1, 2)
	asked := testStart.Add(-time.Hour)
	h.tasks.onCreate = func() {
		h.store.mu.Lock()
		defer h.store.mu.Unlock()
		h.store.planRequests["filed-1"] = []domain.LadoPlanRequest{
			{TaskID: "filed-1", RequestedAt: asked.Add(time.Minute)},
			{TaskID: "filed-1", RequestedAt: asked},
		}
	}
	got, err := h.svc.Approve(context.Background(), testProject, p.ID, false)
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if !got.PlanRequestedAt.Equal(asked) || got.PlanAttempts != 0 || h.tasks.planCount() != 0 {
		t.Fatalf("plan at %v attempts %d calls %d, want the first request recorded without a call", got.PlanRequestedAt, got.PlanAttempts, h.tasks.planCount())
	}
}

func TestFailedPlanRequestsStopAtTheLimit(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.updateSignals()
	p := h.pendingNoteProposal("p1", 1, 2)
	h.tasks.planErr = errors.New("the planner is busy")

	got, err := h.svc.Approve(ctx, testProject, p.ID, false)
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if got.FilingState != domain.LadoSkillProposalFiled || got.PlanAttempts != 1 || got.PlanError == "" || !got.PlanRequestedAt.IsZero() {
		t.Fatalf("proposal = %+v, want filed with one failed plan request", got)
	}
	for i := 0; i < 10; i++ {
		h.svc.tick(ctx)
	}
	got = h.store.proposal(t, p.ID)
	if got.PlanAttempts != domain.LadoSkillProposalPlanAttemptsMax || h.tasks.planCount() != domain.LadoSkillProposalPlanAttemptsMax {
		t.Fatalf("attempts %d calls %d, want %d", got.PlanAttempts, h.tasks.planCount(), domain.LadoSkillProposalPlanAttemptsMax)
	}
	if got.PlanError != "the planner is busy" {
		t.Fatalf("plan error = %q", got.PlanError)
	}

	h.tasks.planErr = nil
	h.svc.tick(ctx)
	if h.tasks.planCount() != domain.LadoSkillProposalPlanAttemptsMax {
		t.Fatalf("calls = %d after the limit", h.tasks.planCount())
	}
}

func TestFailedPlanRequestSucceedsOnALaterLook(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.updateSignals()
	p := h.pendingNoteProposal("p1", 1, 2)
	h.tasks.planErr = errors.New("the planner is busy")
	if _, err := h.svc.Approve(ctx, testProject, p.ID, false); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	h.tasks.planErr = nil
	h.svc.tick(ctx)
	got := h.store.proposal(t, p.ID)
	if got.PlanAttempts != 2 || got.PlanRequestedAt.IsZero() || got.PlanError != "" {
		t.Fatalf("proposal = %+v, want the second request recorded", got)
	}
}

func TestClosedTaskGetsNoPlan(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.updateSignals()
	p := h.pendingNoteProposal("p1", 1, 2)
	h.tasks.planErr = errors.New("the planner is busy")
	if _, err := h.svc.Approve(ctx, testProject, p.ID, false); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	h.tasks.planErr = nil
	task, _, _ := h.store.LadoTask(ctx, "filed-1")
	task.CancelledAt = testStart
	h.store.putTask(task)
	h.svc.tick(ctx)
	if h.tasks.planCount() != 1 {
		t.Fatalf("plans = %d, want only the first failed one", h.tasks.planCount())
	}
}

func TestApproveACreateProposalWithoutNotes(t *testing.T) {
	h := newHarness(t)
	h.queueSignals()
	h.runner.reply = draftThen(draftJSON(createDraft()), keepAll("g1"))
	if run := h.runNow(t); run.Proposed != 1 {
		t.Fatalf("run = %+v", run)
	}
	p := h.store.allProposals()[0]
	got, err := h.svc.Approve(context.Background(), testProject, p.ID, false)
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if got.FilingState != domain.LadoSkillProposalFiled || h.notes.calls != 0 || h.tasks.createCount() != 1 || h.tasks.planCount() != 1 {
		t.Fatalf("proposal %s, note calls %d, creates %d, plans %d", got.FilingState, h.notes.calls, h.tasks.createCount(), h.tasks.planCount())
	}
	in := h.tasks.creates[0]
	if in.Kind != string(domain.LadoSkillProposalCreate) || in.Skill != "queue-lanes" || len(in.Items) != 0 || len(in.Evidence) == 0 {
		t.Fatalf("input = %+v", in)
	}
}
