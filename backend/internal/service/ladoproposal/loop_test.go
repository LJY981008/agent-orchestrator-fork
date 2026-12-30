package ladoproposal

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// refuteAll answers every draft with errorsRule and every critique with
// refute, so each run ends done without a proposal, in two calls, and its
// signals stay.
func refuteAll(t *testing.T) func(int, string) (string, error) {
	return func(_ int, prompt string) (string, error) {
		if lensOf(prompt) == "" {
			return draftReply(t, errorsRule), nil
		}
		return verdictsReply(t, critiqueVerdict{Key: "use-internal-errors", Verdict: domain.LadoRuleVerdictRefute, Reason: "no"}), nil
	}
}

// waitIdle waits for the run a request started to end.
func waitIdle(t *testing.T, f *fixture) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		f.svc.mu.Lock()
		active := f.svc.active
		f.svc.mu.Unlock()
		if active == nil {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the run did not end")
}

func storedRuns(f *fixture) []domain.LadoRuleProposalRun {
	f.store.mu.Lock()
	defer f.store.mu.Unlock()
	return append([]domain.LadoRuleProposalRun(nil), f.store.runs...)
}

func TestSettingsDefaultOffAndRefuseOutOfRange(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	settings, err := f.svc.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if settings.Enabled || settings != domain.DefaultLadoRuleProposalSettings() {
		t.Fatalf("settings = %+v, want the defaults, off", settings)
	}
	bad := domain.DefaultLadoRuleProposalSettings()
	bad.MaxRunsPerDay = 0
	if _, err := f.svc.SetSettings(ctx, bad); !errors.Is(err, domain.ErrLadoRuleProposalSettingsInvalid) {
		t.Fatalf("SetSettings = %v, want invalid", err)
	}
	if f.store.settings != nil {
		t.Fatal("invalid settings were stored")
	}
}

func TestSetSettingsRecordsEnabledAtOnce(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	settings := domain.DefaultLadoRuleProposalSettings()
	settings.WindowDays = 30
	saved, err := f.svc.SetSettings(ctx, settings)
	if err != nil {
		t.Fatal(err)
	}
	if saved.EnabledAt != nil || saved.WindowDays != 30 {
		t.Fatalf("saved = %+v, want no enabledAt while off", saved)
	}

	first := f.now
	settings.Enabled = true
	// A caller's enabledAt is not taken.
	bogus := first.Add(-1000 * day)
	settings.EnabledAt = &bogus
	saved, err = f.svc.SetSettings(ctx, settings)
	if err != nil {
		t.Fatal(err)
	}
	if saved.EnabledAt == nil || !saved.EnabledAt.Equal(first) {
		t.Fatalf("enabledAt = %v, want %v", saved.EnabledAt, first)
	}
	select {
	case <-f.svc.kick:
	default:
		t.Fatal("turning the runs on did not wake the loop")
	}

	f.now = f.now.Add(10 * day)
	settings.Enabled, settings.EnabledAt = false, nil
	if _, err := f.svc.SetSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	settings.Enabled = true
	saved, err = f.svc.SetSettings(ctx, settings)
	if err != nil {
		t.Fatal(err)
	}
	if !saved.EnabledAt.Equal(first) {
		t.Fatalf("enabledAt = %v after turning on again, want the first %v", saved.EnabledAt, first)
	}
}

func TestRequestRunRefusesAtDailyLimit(t *testing.T) {
	f := newFixture(t)
	settings := domain.DefaultLadoRuleProposalSettings()
	settings.MaxRunsPerDay = 1
	f.store.settings = &settings
	// A run without a call does not count.
	f.store.runs = append(f.store.runs,
		domain.LadoRuleProposalRun{ID: "old", ProjectID: testProject, State: domain.LadoRuleRunDone, Calls: 4, StartedAt: f.now.Add(-25 * time.Hour)},
		domain.LadoRuleProposalRun{ID: "quiet", ProjectID: testProject, State: domain.LadoRuleRunNothingToDo, StartedAt: f.now.Add(-time.Hour)},
	)
	repeatedComments(f)
	f.runner.reply = refuteAll(t)
	ctx := context.Background()
	run, err := f.svc.RequestRun(ctx, testProject)
	if err != nil {
		t.Fatalf("RequestRun = %v, want a run under the limit", err)
	}
	if run.State != domain.LadoRuleRunRunning || run.Trigger != domain.LadoRuleRunManual {
		t.Fatalf("run = %+v, want a manual run running", run)
	}
	waitIdle(t, f)

	if _, err := f.svc.RequestRun(ctx, testProject); !errors.Is(err, domain.ErrLadoRuleProposalLimit) {
		t.Fatalf("RequestRun = %v, want the daily limit", err)
	}
	if got := len(storedRuns(f)); got != 3 {
		t.Fatalf("runs = %d, want no run stored past the limit", got)
	}
}

func TestRequestRunReturnsTheRunningRun(t *testing.T) {
	f := newFixture(t)
	repeatedComments(f)
	release := make(chan struct{})
	refute := refuteAll(t)
	f.runner.reply = func(call int, prompt string) (string, error) {
		if call == 1 {
			<-release
		}
		return refute(call, prompt)
	}
	ctx := context.Background()
	first, err := f.svc.RequestRun(ctx, testProject)
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.svc.RequestRun(ctx, "proj-2")
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID || second.ProjectID != testProject {
		t.Fatalf("second request = %+v, want the running run %s", second, first.ID)
	}
	close(release)
	waitIdle(t, f)
	runs := storedRuns(f)
	if len(runs) != 1 || runs[0].State != domain.LadoRuleRunDone {
		t.Fatalf("runs = %+v, want one done run", runs)
	}
}

func TestRequestRunJudgesSameSignalsAgainWhileOff(t *testing.T) {
	f := newFixture(t)
	repeatedComments(f)
	f.runner.reply = refuteAll(t)
	ctx := context.Background()
	for i := range 2 {
		if _, err := f.svc.RequestRun(ctx, testProject); err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
		waitIdle(t, f)
	}
	runs := storedRuns(f)
	if len(runs) != 2 || runs[1].State != domain.LadoRuleRunDone || runs[1].Reason == domain.LadoRuleRunReasonNoNewSignals {
		t.Fatalf("runs = %+v, want the same signals judged twice", runs)
	}
	if runs[0].Calls != 2 || runs[1].Calls != 2 || f.runner.calls() != 4 {
		t.Fatalf("runs = %+v after %d calls, want a draft and a critique each", runs, f.runner.calls())
	}
}

func TestRequestRunAfterWaitIsRefused(t *testing.T) {
	f := newFixture(t)
	f.svc.Wait()
	if _, err := f.svc.RequestRun(context.Background(), testProject); !errors.Is(err, errStopped) {
		t.Fatalf("RequestRun = %v, want stopped", err)
	}
}

func TestTickDoesNotRunWhileOff(t *testing.T) {
	f := newFixture(t)
	repeatedComments(f)
	rule := oldRule(f, "lado-rule-old", 200*day)
	f.rules.put(rule)
	p := retireProposal(t, f, rule)
	rule.Version.Number = 2
	f.rules.put(rule)

	f.svc.tick(context.Background())
	if len(storedRuns(f)) != 0 || f.runner.calls() != 0 {
		t.Fatal("a tick ran while the runs are off")
	}
	if got := proposalOf(t, f, p.ID); got.State != domain.LadoRuleProposalStale {
		t.Fatalf("retire proposal = %s, want stale even while off", got.State)
	}
}

func TestTickRunsDueProjects(t *testing.T) {
	f := newFixture(t)
	const second domain.ProjectID = "proj-2"
	f.svc.deps.Projects = func(context.Context) ([]domain.ProjectID, error) {
		return []domain.ProjectID{testProject, second}, nil
	}
	repeatedComments(f)
	f.runner.reply = refuteAll(t)
	settings := enabledSince(f, f.now)
	ctx := context.Background()

	f.svc.tick(ctx)
	runs := storedRuns(f)
	if len(runs) != 2 || runs[0].ProjectID != testProject || runs[1].ProjectID != second {
		t.Fatalf("runs = %+v, want one per project", runs)
	}
	for _, run := range runs {
		if run.Trigger != domain.LadoRuleRunSchedule || run.State == domain.LadoRuleRunRunning {
			t.Fatalf("run = %+v, want a finished scheduled run", run)
		}
	}

	f.now = f.now.Add(time.Duration(settings.IntervalHours)*time.Hour - time.Minute)
	f.svc.tick(ctx)
	if got := len(storedRuns(f)); got != 2 {
		t.Fatalf("runs = %d before intervalHours passed, want 2", got)
	}

	f.now = f.now.Add(time.Minute)
	f.svc.tick(ctx)
	runs = storedRuns(f)
	if len(runs) != 4 {
		t.Fatalf("runs = %d after intervalHours, want 4", len(runs))
	}
	if runs[2].Reason != domain.LadoRuleRunReasonNoNewSignals || runs[2].Calls != 0 {
		t.Fatalf("scheduled run of the same signals = %+v, want no_new_signals", runs[2])
	}
}

func TestTickStopsAtDailyLimit(t *testing.T) {
	f := newFixture(t)
	f.svc.deps.Projects = func(context.Context) ([]domain.ProjectID, error) {
		return []domain.ProjectID{testProject, "proj-2"}, nil
	}
	repeatedComments(f)
	f.runner.reply = refuteAll(t)
	settings := enabledSince(f, f.now)
	settings.MaxRunsPerDay = 1
	f.store.settings = &settings

	f.svc.tick(context.Background())
	runs := storedRuns(f)
	if len(runs) != 1 || runs[0].ProjectID != testProject || runs[0].Calls == 0 {
		t.Fatalf("runs = %+v, want only the first project's run", runs)
	}
}

func TestTickMakesRetireProposalsWhileOn(t *testing.T) {
	f := newFixture(t)
	f.svc.deps.Projects = nil
	f.rules.put(oldRule(f, "lado-rule-old", 200*day))
	enabledSince(f, f.now.Add(-300*day))
	f.svc.tick(context.Background())
	if got := retireProposals(f); len(got) != 1 {
		t.Fatalf("retire proposals = %d, want 1", len(got))
	}
}

func TestStartEndsInterruptedRunsAndKickRuns(t *testing.T) {
	f := newFixture(t)
	f.svc.firstTick, f.svc.every = time.Hour, time.Hour
	f.store.runs = append(f.store.runs, domain.LadoRuleProposalRun{
		ID: "left", ProjectID: testProject, State: domain.LadoRuleRunRunning, StartedAt: f.now.Add(-time.Hour),
	})
	repeatedComments(f)
	f.runner.reply = refuteAll(t)
	ctx, cancel := context.WithCancel(context.Background())
	f.svc.Start(ctx)
	if runs := storedRuns(f); runs[0].State != domain.LadoRuleRunFailed || runs[0].Reason != domain.LadoRuleRunReasonInterrupted {
		t.Fatalf("left run = %+v, want failed as interrupted", runs[0])
	}

	f.now = f.now.Add(8 * day)
	settings := domain.DefaultLadoRuleProposalSettings()
	settings.Enabled = true
	if _, err := f.svc.SetSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		runs := storedRuns(f)
		if len(runs) == 2 && runs[1].State != domain.LadoRuleRunRunning {
			if runs[1].Trigger != domain.LadoRuleRunSchedule {
				t.Fatalf("run = %+v, want a scheduled run", runs[1])
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("runs = %+v, want the kick to run the project", runs)
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	f.svc.Wait()
}

func TestFollowFreesTheKeyWhenTheIssueTaskEnds(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	cancelled := issueProposal(t, f, "push-guard")
	removed := issueProposal(t, f, "test-gate")
	for _, p := range []domain.LadoRuleProposal{cancelled, removed} {
		if _, err := f.svc.Approve(ctx, p.ID, domain.LadoRuleProposalApproval{}); err != nil {
			t.Fatalf("Approve %s: %v", p.Key, err)
		}
	}
	f.svc.follow(ctx)
	for _, p := range f.store.stored() {
		if p.ClosedAt != nil {
			t.Fatalf("%s closed while its task is open", p.Key)
		}
	}

	f.tasks.mu.Lock()
	task := f.tasks.tasks["task-1"]
	task.CancelledAt = f.now
	f.tasks.tasks["task-1"] = task
	delete(f.tasks.tasks, "task-2")
	f.tasks.mu.Unlock()
	f.now = f.now.Add(time.Hour)
	f.svc.tick(ctx)
	for _, p := range f.store.stored() {
		if p.ClosedAt == nil || !p.ClosedAt.Equal(f.now) {
			t.Fatalf("%s closed at %v, want %v", p.Key, p.ClosedAt, f.now)
		}
	}
	if len(f.tasks.plans) != 2 {
		t.Fatalf("plans = %d, want one per approval", len(f.tasks.plans))
	}

	f.now = f.now.Add(time.Hour)
	again := issueProposal(t, f, "push-guard")
	views, err := f.svc.List(ctx, domain.LadoRuleProposalFilter{ProjectID: testProject})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range views {
		if v.ID != again.ID {
			continue
		}
		if v.RecurrenceOf != cancelled.ID || v.IssueDraft == nil || !strings.Contains(v.IssueDraft.Body, "keep push-guard") {
			t.Fatalf("recurrence view = %+v", v)
		}
		return
	}
	t.Fatalf("the new proposal is not listed: %+v", views)
}

func TestFollowWaitsForAnUnconfirmedIssue(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	p := issueProposal(t, f, "push-guard")
	if ok, err := f.store.DecideLadoRuleProposalFiling(ctx, domain.LadoRuleProposalFilingDecision{
		ID: p.ID, From: domain.LadoRuleProposalPending, To: domain.LadoRuleProposalApproved,
		Filing: domain.LadoRuleFilingFiling, Actor: actorDeveloper, At: f.now,
	}); err != nil || !ok {
		t.Fatalf("approve: %v %v", ok, err)
	}
	if ok, err := f.store.SetLadoRuleProposalFiling(ctx, p.ID, domain.LadoRuleFilingFiling, domain.LadoRuleFilingUnconfirmed, "task-1", ""); err != nil || !ok {
		t.Fatalf("leave it unconfirmed: %v %v", ok, err)
	}
	filing := func() domain.LadoRuleProposal {
		got, err := f.store.LadoRuleProposal(ctx, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	f.now = f.now.Add(time.Hour)
	f.svc.follow(ctx)
	if got := filing(); got.FilingState != domain.LadoRuleFilingUnconfirmed {
		t.Fatalf("filing = %q before its task shows, want unconfirmed", got.FilingState)
	}

	f.tasks.mu.Lock()
	f.tasks.tasks["task-1"] = domain.LadoTask{ID: "task-1", ProjectID: testProject, IssueRef: "github:acme/app#7"}
	f.tasks.mu.Unlock()
	f.svc.follow(ctx)
	f.svc.follow(ctx)
	if got := filing(); got.FilingState != domain.LadoRuleFilingFiled || got.IssueRef != "github:acme/app#7" || got.PlanRequestedAt == nil {
		t.Fatalf("after the task linked its issue = %+v", got)
	}
	if len(f.tasks.plans) != 1 || len(f.tasks.creates) != 0 {
		t.Fatalf("plans = %d, creates = %d, want one plan and no new issue", len(f.tasks.plans), len(f.tasks.creates))
	}

	lost := issueProposal(t, f, "test-gate")
	if ok, err := f.store.DecideLadoRuleProposalFiling(ctx, domain.LadoRuleProposalFilingDecision{
		ID: lost.ID, From: domain.LadoRuleProposalPending, To: domain.LadoRuleProposalApproved,
		Filing: domain.LadoRuleFilingFiling, Actor: actorDeveloper, At: f.now,
	}); err != nil || !ok {
		t.Fatalf("approve: %v %v", ok, err)
	}
	if ok, err := f.store.SetLadoRuleProposalFiling(ctx, lost.ID, domain.LadoRuleFilingFiling, domain.LadoRuleFilingUnconfirmed, "task-9", ""); err != nil || !ok {
		t.Fatalf("leave it unconfirmed: %v %v", ok, err)
	}
	f.now = f.now.Add(unconfirmedWait - time.Minute)
	f.svc.follow(ctx)
	if got, _ := f.store.LadoRuleProposal(ctx, lost.ID); got.FilingState != domain.LadoRuleFilingUnconfirmed {
		t.Fatalf("filing = %q before the wait ends, want unconfirmed", got.FilingState)
	}
	f.now = f.now.Add(time.Minute)
	f.svc.follow(ctx)
	if got, _ := f.store.LadoRuleProposal(ctx, lost.ID); got.FilingState != domain.LadoRuleFilingInterrupted || got.ClosedAt != nil {
		t.Fatalf("after the wait = %+v, want interrupted and still holding its key", got)
	}
}
