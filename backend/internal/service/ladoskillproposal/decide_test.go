package ladoskillproposal

import (
	"context"
	"errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// proposedUpdate runs the update signals with a kept queue-parts draft and
// returns the proposal the run stored.
func proposedUpdate(t *testing.T, h *harness) domain.LadoSkillProposal {
	t.Helper()
	h.updateSignals()
	h.runner.reply = draftThen(draftJSON(updateDraft()), keepAll("g1"))
	run := h.runNow(t)
	if run.Proposed != 1 {
		t.Fatalf("run = %+v, want one proposal", run)
	}
	all := h.store.allProposals()
	if len(all) != 1 {
		t.Fatalf("proposals = %d, want 1", len(all))
	}
	return all[0]
}

func TestApproveFilesTheIssueAndRequestsThePlan(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	p := proposedUpdate(t, h)
	if h.tasks.createCount() != 0 || h.tasks.planCount() != 0 {
		t.Fatalf("a run filed something: creates %d, plans %d", h.tasks.createCount(), h.tasks.planCount())
	}

	got, err := h.svc.Approve(ctx, testProject, p.ID, false)
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if got.State != domain.LadoSkillProposalApproved || got.FilingState != domain.LadoSkillProposalFiled {
		t.Fatalf("proposal = %s/%s, want approved/filed", got.State, got.FilingState)
	}
	if got.TaskID != "filed-1" || got.IssueRef != "github:acme/demo#101" || got.DecidedBy != actorDeveloper {
		t.Fatalf("proposal = %+v", got)
	}
	if got.PlanRequestedAt.IsZero() || got.PlanAttempts != 1 || got.PlanError != "" {
		t.Fatalf("plan = %v attempts %d error %q", got.PlanRequestedAt, got.PlanAttempts, got.PlanError)
	}
	if h.tasks.createCount() != 1 || h.tasks.planCount() != 1 || h.notes.calls != 1 {
		t.Fatalf("creates %d plans %d note calls %d, want 1 each", h.tasks.createCount(), h.tasks.planCount(), h.notes.calls)
	}
	for _, id := range []domain.LadoSkillNoteID{1, 2, 3} {
		if n := h.store.note(id); n.State != domain.LadoSkillNoteAssigned || n.AssignedTaskID != "filed-1" {
			t.Fatalf("note %d = %s/%s, want assigned to filed-1", id, n.State, n.AssignedTaskID)
		}
	}
	in := h.tasks.creates[0]
	if in.Kind != string(domain.LadoSkillProposalUpdate) || in.Skill != "queue-parts" || in.Title != "Fix queue-parts" {
		t.Fatalf("input = %+v", in)
	}
	issues := map[string]int{}
	for _, item := range in.Items {
		issues[item.SourceIssue]++
	}
	if len(in.Items) == 0 || issues[""] != 0 {
		t.Fatalf("items = %+v, want every note with its issue", in.Items)
	}
	if len(in.Evidence) == 0 {
		t.Fatal("input has no evidence")
	}

	if _, err := h.svc.Approve(ctx, testProject, p.ID, false); !errors.Is(err, domain.ErrLadoSkillProposalDecided) {
		t.Fatalf("second Approve = %v, want ErrLadoSkillProposalDecided", err)
	}
	h.svc.tick(ctx)
	if h.tasks.createCount() != 1 || h.tasks.planCount() != 1 {
		t.Fatalf("after a second approval and a tick: creates %d plans %d", h.tasks.createCount(), h.tasks.planCount())
	}
}

func TestApproveThatMadeNothingIsPendingAgain(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*harness)
		want  error
	}{
		{"upkeep open", func(h *harness) { h.notes.upkeepOpen = true }, domain.ErrLadoSkillUpkeepOpen},
		{"tracker refuses", func(h *harness) { h.tasks.refuse = errors.New("tracker down") }, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.updateSignals()
			p := h.pendingNoteProposal("p1", 1, 2, 3)
			tc.setup(h)
			_, err := h.svc.Approve(context.Background(), testProject, p.ID, false)
			if err == nil {
				t.Fatal("Approve succeeded")
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("Approve = %v, want %v", err, tc.want)
			}
			got := h.store.proposal(t, p.ID)
			if got.State != domain.LadoSkillProposalPending || got.FilingState != domain.LadoSkillProposalFilingNone || got.DecidedBy != "" || !got.DecidedAt.IsZero() {
				t.Fatalf("proposal = %+v, want pending without a decision", got)
			}
			for _, id := range []domain.LadoSkillNoteID{1, 2, 3} {
				if n := h.store.note(id); n.State != domain.LadoSkillNoteOpen {
					t.Fatalf("note %d = %s, want open", id, n.State)
				}
			}
		})
	}
}

func TestApproveClosesAChangedProposal(t *testing.T) {
	t.Run("a note another task took", func(t *testing.T) {
		h := newHarness(t)
		h.updateSignals()
		p := h.pendingNoteProposal("p1", 1, 2)
		h.store.setNoteState(2, domain.LadoSkillNoteAssigned, "other")
		_, err := h.svc.Approve(context.Background(), testProject, p.ID, false)
		if !errors.Is(err, domain.ErrLadoSkillProposalStale) {
			t.Fatalf("Approve = %v, want ErrLadoSkillProposalStale", err)
		}
		if got := h.store.proposal(t, p.ID); got.State != domain.LadoSkillProposalStale || got.DecidedBy != actorLADO {
			t.Fatalf("proposal = %s by %q, want stale by lado", got.State, got.DecidedBy)
		}
		if h.tasks.createCount() != 0 {
			t.Fatalf("creates = %d, want 0", h.tasks.createCount())
		}
	})
	t.Run("ladoskill reports the notes changed", func(t *testing.T) {
		h := newHarness(t)
		h.updateSignals()
		p := h.pendingNoteProposal("p1", 1, 2)
		// The note changes between the service's read and the upkeep lock.
		calls := 0
		h.svc.deps.Notes = changingNotes{fakeNotes: h.notes, before: func() {
			calls++
			h.store.setNoteState(1, domain.LadoSkillNoteDismissed, "")
		}}
		_, err := h.svc.Approve(context.Background(), testProject, p.ID, false)
		if !errors.Is(err, domain.ErrLadoSkillProposalStale) {
			t.Fatalf("Approve = %v, want ErrLadoSkillProposalStale", err)
		}
		if calls != 1 {
			t.Fatalf("CreateFromNotes calls = %d", calls)
		}
		if got := h.store.proposal(t, p.ID); got.State != domain.LadoSkillProposalStale {
			t.Fatalf("proposal = %s, want stale", got.State)
		}
		if h.tasks.createCount() != 0 {
			t.Fatalf("creates = %d, want 0", h.tasks.createCount())
		}
	})
}

// changingNotes runs before inside CreateFromNotes, as a note change that
// lands between the service's read and the upkeep lock.
type changingNotes struct {
	*fakeNotes
	before func()
}

func (n changingNotes) CreateFromNotes(ctx context.Context, project domain.ProjectID, ids []domain.LadoSkillNoteID, create func(context.Context) (domain.LadoTask, error)) (domain.LadoTask, error) {
	n.before()
	return n.fakeNotes.CreateFromNotes(ctx, project, ids, create)
}

func TestDismissedNoteMakesTheProposalStale(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.updateSignals()
	p1 := h.pendingNoteProposal("p1", 1, 2)
	p2 := h.pendingNoteProposal("p2", 3)
	h.store.setNoteState(1, domain.LadoSkillNoteDismissed, "")

	if _, err := h.svc.Approve(ctx, testProject, p1.ID, false); !errors.Is(err, domain.ErrLadoSkillProposalStale) {
		t.Fatalf("Approve = %v, want ErrLadoSkillProposalStale", err)
	}
	if got := h.store.proposal(t, p1.ID); got.State != domain.LadoSkillProposalStale {
		t.Fatalf("p1 = %s, want stale", got.State)
	}

	h.store.setNoteState(3, domain.LadoSkillNoteDismissed, "")
	h.svc.tick(ctx)
	if got := h.store.proposal(t, p2.ID); got.State != domain.LadoSkillProposalStale || got.DecidedBy != actorLADO {
		t.Fatalf("p2 = %s by %q, want stale by lado after a tick", got.State, got.DecidedBy)
	}
	if h.tasks.createCount() != 0 || h.runner.calls() != 0 {
		t.Fatalf("creates %d calls %d, want none", h.tasks.createCount(), h.runner.calls())
	}
}

// interruptedApproval stores a proposal a daemon stopped while filing it,
// then restarts the service: Start marks it interrupted.
func interruptedApproval(t *testing.T, h *harness, notes ...domain.LadoSkillNoteID) domain.LadoSkillProposal {
	t.Helper()
	p := h.pendingNoteProposal("p1", notes...)
	ok, err := h.store.DecideLadoSkillProposal(context.Background(), domain.LadoSkillProposalDecision{
		ID: p.ID, From: domain.LadoSkillProposalPending, FromFiling: domain.LadoSkillProposalFilingNone,
		To: domain.LadoSkillProposalApproved, Filing: domain.LadoSkillProposalFiling, Actor: actorDeveloper, At: h.clock.Now(),
	})
	if err != nil || !ok {
		t.Fatalf("approve in the store: %v %v", ok, err)
	}
	h.svc = h.newService()
	ctx, cancel := context.WithCancel(context.Background())
	h.svc.Start(ctx)
	cancel()
	h.svc.Wait()
	h.svc = h.newService()
	got := h.store.proposal(t, p.ID)
	if got.FilingState != domain.LadoSkillProposalInterrupted {
		t.Fatalf("after Start the proposal is %s/%s, want interrupted", got.State, got.FilingState)
	}
	return got
}

func TestRetryAnInterruptedApproval(t *testing.T) {
	t.Run("notes assigned to the task: link it", func(t *testing.T) {
		h := newHarness(t)
		ctx := context.Background()
		h.updateSignals()
		h.store.putTask(domain.LadoTask{ID: "made", ProjectID: testProject, IssueRef: "github:acme/demo#55"})
		p := interruptedApproval(t, h, 1, 2)
		h.store.setNoteState(1, domain.LadoSkillNoteAssigned, "made")
		h.store.setNoteState(2, domain.LadoSkillNoteAssigned, "made")

		if _, err := h.svc.Approve(ctx, testProject, p.ID, false); !errors.Is(err, domain.ErrLadoSkillProposalInterrupted) {
			t.Fatalf("Approve without retry = %v, want ErrLadoSkillProposalInterrupted", err)
		}
		got, err := h.svc.Approve(ctx, testProject, p.ID, true)
		if err != nil {
			t.Fatalf("retry: %v", err)
		}
		if got.FilingState != domain.LadoSkillProposalFiled || got.TaskID != "made" || got.IssueRef != "github:acme/demo#55" {
			t.Fatalf("proposal = %+v, want filed on made", got)
		}
		if h.tasks.createCount() != 0 || h.tasks.planCount() != 1 {
			t.Fatalf("creates %d plans %d, want 0 and 1", h.tasks.createCount(), h.tasks.planCount())
		}
	})
	t.Run("all notes open: file anew", func(t *testing.T) {
		h := newHarness(t)
		h.updateSignals()
		p := interruptedApproval(t, h, 1, 2)
		got, err := h.svc.Approve(context.Background(), testProject, p.ID, true)
		if err != nil {
			t.Fatalf("retry: %v", err)
		}
		if got.FilingState != domain.LadoSkillProposalFiled || got.TaskID != "filed-1" || h.tasks.createCount() != 1 {
			t.Fatalf("proposal = %+v creates %d", got, h.tasks.createCount())
		}
	})
	t.Run("a retry that makes nothing stays interrupted", func(t *testing.T) {
		h := newHarness(t)
		h.updateSignals()
		p := interruptedApproval(t, h, 1, 2)
		h.tasks.refuse = errors.New("tracker down")
		if _, err := h.svc.Approve(context.Background(), testProject, p.ID, true); err == nil {
			t.Fatal("retry succeeded")
		}
		if got := h.store.proposal(t, p.ID); got.State != domain.LadoSkillProposalApproved || got.FilingState != domain.LadoSkillProposalInterrupted {
			t.Fatalf("proposal = %s/%s, want approved/interrupted", got.State, got.FilingState)
		}
	})
	t.Run("mixed notes: stale", func(t *testing.T) {
		h := newHarness(t)
		h.updateSignals()
		h.store.putTask(domain.LadoTask{ID: "made", ProjectID: testProject, IssueRef: "github:acme/demo#55"})
		p := interruptedApproval(t, h, 1, 2)
		h.store.setNoteState(1, domain.LadoSkillNoteAssigned, "made")
		_, err := h.svc.Approve(context.Background(), testProject, p.ID, true)
		if !errors.Is(err, domain.ErrLadoSkillProposalStale) {
			t.Fatalf("retry = %v, want ErrLadoSkillProposalStale", err)
		}
		if got := h.store.proposal(t, p.ID); got.State != domain.LadoSkillProposalStale {
			t.Fatalf("proposal = %s, want stale", got.State)
		}
		if h.tasks.createCount() != 0 {
			t.Fatalf("creates = %d, want 0", h.tasks.createCount())
		}
	})
	t.Run("reject it", func(t *testing.T) {
		h := newHarness(t)
		h.updateSignals()
		p := interruptedApproval(t, h, 1, 2)
		got, err := h.svc.Reject(context.Background(), testProject, p.ID, "  not now ")
		if err != nil {
			t.Fatalf("Reject: %v", err)
		}
		if got.State != domain.LadoSkillProposalRejected || got.FilingState != domain.LadoSkillProposalFilingNone || got.RejectReason != "not now" {
			t.Fatalf("proposal = %+v", got)
		}
	})
}

func TestReject(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.updateSignals()
	p := h.pendingNoteProposal("p1", 1, 2)

	if _, err := h.svc.Reject(ctx, "other", p.ID, ""); !errors.Is(err, domain.ErrLadoSkillProposalNotFound) {
		t.Fatalf("Reject of another project = %v, want ErrLadoSkillProposalNotFound", err)
	}
	if _, err := h.svc.Approve(ctx, "other", p.ID, false); !errors.Is(err, domain.ErrLadoSkillProposalNotFound) {
		t.Fatalf("Approve of another project = %v, want ErrLadoSkillProposalNotFound", err)
	}
	got, err := h.svc.Reject(ctx, testProject, p.ID, "wrong skill")
	if err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if got.State != domain.LadoSkillProposalRejected || got.DecidedBy != actorDeveloper || got.RejectReason != "wrong skill" {
		t.Fatalf("proposal = %+v", got)
	}
	if _, err := h.svc.Reject(ctx, testProject, p.ID, ""); !errors.Is(err, domain.ErrLadoSkillProposalDecided) {
		t.Fatalf("second Reject = %v, want ErrLadoSkillProposalDecided", err)
	}
	if _, err := h.svc.Approve(ctx, testProject, p.ID, false); !errors.Is(err, domain.ErrLadoSkillProposalDecided) {
		t.Fatalf("Approve of a rejected proposal = %v, want ErrLadoSkillProposalDecided", err)
	}
	if h.tasks.createCount() != 0 {
		t.Fatalf("creates = %d, want 0", h.tasks.createCount())
	}
}
