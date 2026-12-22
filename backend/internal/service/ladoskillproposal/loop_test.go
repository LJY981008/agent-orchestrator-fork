package ladoskillproposal

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// waitFor polls cond until it holds or a few seconds pass.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestStartEndsTheInterruptedRuns(t *testing.T) {
	h := newHarness(t)
	_ = h.store.CreateLadoSkillProposalRun(context.Background(), domain.LadoSkillProposalRun{
		ID: "old", ProjectID: testProject, Trigger: domain.LadoSkillProposalRunManual,
		State: domain.LadoSkillProposalRunRunning, StartedAt: testStart.Add(-time.Hour),
	})
	ctx, cancel := context.WithCancel(context.Background())
	h.svc.Start(ctx)
	cancel()
	h.svc.Wait()
	run := h.runByID(t, "old")
	if run.State != domain.LadoSkillProposalRunFailed || run.Reason != domain.LadoSkillProposalReasonInterrupted || run.FinishedAt.IsZero() {
		t.Fatalf("run = %+v, want failed as interrupted", run)
	}
}

func TestLoopRunsAnEnabledProject(t *testing.T) {
	h := newHarness(t)
	h.enable(nil)
	h.queueSignals()
	h.runner.reply = draftThen(draftJSON(createDraft()), keepAll("g1"))
	h.svc.firstTick, h.svc.every = time.Millisecond, time.Hour

	ctx, cancel := context.WithCancel(context.Background())
	h.svc.Start(ctx)
	waitFor(t, "a scheduled run", func() bool {
		runs := h.store.allRuns()
		return len(runs) == 1 && runs[0].State != domain.LadoSkillProposalRunRunning
	})
	cancel()
	h.svc.Wait()
	run := h.lastRun(t)
	if run.Trigger != domain.LadoSkillProposalRunSchedule || run.State != domain.LadoSkillProposalRunDone || run.Proposed != 1 {
		t.Fatalf("run = %+v, want a done scheduled run with one proposal", run)
	}
	if _, err := h.svc.RequestRun(context.Background(), testProject); !errors.Is(err, errStopped) {
		t.Fatalf("RequestRun after Wait = %v, want errStopped", err)
	}
}

func TestKickWakesTheLoop(t *testing.T) {
	h := newHarness(t)
	h.enable(nil)
	h.svc.firstTick, h.svc.every = time.Hour, time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	defer func() {
		cancel()
		h.svc.Wait()
	}()
	h.svc.Start(ctx)
	h.svc.Kick()
	h.svc.Kick() // a second kick while one waits does not block
	waitFor(t, "a run after the kick", func() bool { return len(h.store.allRuns()) > 0 })
}

func TestRequestRunWhileARunRunsReturnsIt(t *testing.T) {
	h := newHarness(t)
	h.queueSignals()
	release := make(chan struct{})
	h.runner.reply = func(_ int, prompt string) (string, error) {
		<-release
		return draftThen(draftJSON(createDraft()), keepAll("g1"))(0, prompt)
	}
	first, err := h.svc.RequestRun(context.Background(), testProject)
	if err != nil {
		t.Fatalf("RequestRun: %v", err)
	}
	waitFor(t, "the first agent call", func() bool { return h.runner.calls() == 1 })
	second, err := h.svc.RequestRun(context.Background(), testProject)
	if err != nil {
		t.Fatalf("second RequestRun: %v", err)
	}
	if second.ID != first.ID || second.State != domain.LadoSkillProposalRunRunning {
		t.Fatalf("second = %+v, want the running run %s", second, first.ID)
	}
	close(release)
	h.svc.wg.Wait()
	if runs := h.store.allRuns(); len(runs) != 1 || runs[0].State != domain.LadoSkillProposalRunDone {
		t.Fatalf("runs = %+v, want one done run", runs)
	}
}

func TestRunOutlivesTheRequest(t *testing.T) {
	h := newHarness(t)
	h.queueSignals()
	h.runner.reply = draftThen(draftJSON(createDraft()), keepAll("g1"))
	ctx, cancel := context.WithCancel(context.Background())
	run, err := h.svc.RequestRun(ctx, testProject)
	cancel()
	if err != nil {
		t.Fatalf("RequestRun: %v", err)
	}
	h.svc.wg.Wait()
	if got := h.runByID(t, run.ID); got.State != domain.LadoSkillProposalRunDone || got.Proposed != 1 {
		t.Fatalf("run = %+v, want done after the request ended", got)
	}
}

func TestScheduledRunWaitsForTheInterval(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.enable(nil)
	h.svc.tick(ctx)
	if n := len(h.store.allRuns()); n != 1 {
		t.Fatalf("runs after the first tick = %d, want 1", n)
	}
	h.clock.Add(time.Hour)
	h.svc.tick(ctx)
	if n := len(h.store.allRuns()); n != 1 {
		t.Fatalf("runs an hour later = %d, want 1", n)
	}
	h.clock.Add(time.Duration(domain.DefaultLadoSkillProposalSettings(testProject).IntervalHours) * time.Hour)
	h.svc.tick(ctx)
	if n := len(h.store.allRuns()); n != 2 {
		t.Fatalf("runs after the interval = %d, want 2", n)
	}
}
