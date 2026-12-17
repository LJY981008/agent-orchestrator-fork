package ladousage

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/store"
)

// The real store lists the completion checks the usage reads.
var _ CompletionStore = (*store.Store)(nil)

// completionUsageStore is the fake store with completion checks.
type completionUsageStore struct {
	*fakeStore
	checks []domain.LadoCompletionCheck
}

func (c *completionUsageStore) LadoCompletionChecksByTask(_ context.Context, id domain.LadoTaskID) ([]domain.LadoCompletionCheck, error) {
	var out []domain.LadoCompletionCheck
	for _, check := range c.checks {
		if check.TaskID == id {
			out = append(out, check)
		}
	}
	return out, nil
}

func (c *completionUsageStore) LadoCompletionChecksSince(_ context.Context, since, until time.Time) ([]domain.LadoCompletionCheck, error) {
	var out []domain.LadoCompletionCheck
	for _, check := range c.checks {
		if !check.CreatedAt.Before(since) && (until.IsZero() || check.CreatedAt.Before(until)) {
			out = append(out, check)
		}
	}
	return out, nil
}

// judgedChecks are the checks of the parts task: the integration worker's,
// judged incomplete by two judges (the first failed) and rated agree, and a
// part's, judged complete; and one of another task, its judge deleted.
func judgedChecks() []domain.LadoCompletionCheck {
	return []domain.LadoCompletionCheck{
		{
			ID: "c-integ", TaskID: taskID, ExecutionSessionID: "integ-1", Role: domain.LadoRoleIntegration, State: domain.LadoCompletionIncomplete,
			Result: domain.LadoCompletionResultIncomplete, Rating: domain.LadoCompletionAgree, JudgeSessions: []domain.SessionID{"judge-1", "judge-2"},
			CreatedAt: t0.Add(6 * time.Hour), StartedAt: t0.Add(6 * time.Hour), JudgedAt: t0.Add(6*time.Hour + 10*time.Minute),
		},
		{
			ID: "c-part", TaskID: taskID, ExecutionSessionID: "part-a-2", Role: domain.LadoRolePart, PartID: "a", State: domain.LadoCompletionComplete,
			Result: domain.LadoCompletionResultComplete, JudgeSessions: []domain.SessionID{"judge-3"},
			CreatedAt: t0.Add(3 * time.Hour), StartedAt: t0.Add(3 * time.Hour), JudgedAt: t0.Add(3*time.Hour + 4*time.Minute),
		},
		{
			ID: "c-other", TaskID: "task-2", ExecutionSessionID: "other", State: domain.LadoCompletionJudging,
			JudgeSessions: []domain.SessionID{"judge-gone"}, CreatedAt: t0.Add(7 * time.Hour),
		},
	}
}

// A task's usage lists its completion judges after its executions, under
// the role judge with each attempt's number, and adds their cost.
func TestCompletionJudgesAddToTheTaskUsage(t *testing.T) {
	f := newFakeStore()
	u := seedPartsTask(f)
	u["judge-1"] = usageOf(100_000_000, 10, 0, 1)
	u["judge-2"] = usageOf(200_000_000, 20, 0, 2)
	u["judge-3"] = usageOf(300_000_000, 30, 0, 3)
	cs := &completionUsageStore{fakeStore: f, checks: judgedChecks()}
	svc := New(Deps{Store: cs, Usage: u, Clock: func() time.Time { return t0.Add(8 * time.Hour) }, Log: quietLog()})
	got, err := svc.TaskUsage(context.Background(), taskID)
	if err != nil {
		t.Fatalf("TaskUsage: %v", err)
	}
	judges := got.Sessions[len(got.Sessions)-3:]
	want := []struct {
		id      domain.SessionID
		part    string
		queue   domain.LadoQueueEntryID
		attempt int
	}{{"judge-1", "", "q1", 1}, {"judge-2", "", "q1", 2}, {"judge-3", "a", "q1", 1}}
	for i, w := range want {
		j := judges[i]
		if j.SessionID != w.id || j.Role != domain.LadoSessionJudge || j.PartID != w.part || j.QueueEntryID != w.queue || j.Attempt != w.attempt {
			t.Errorf("judge %d = %+v, want %+v", i, j, w)
		}
	}
	if got.CostNanos != 28_600_000_000 {
		t.Errorf("cost = %d, want the task's 28.0 and the judges' 0.6", got.CostNanos)
	}
	// The judge is a usage role, not one of the timings'.
	if slices.Contains(domain.LadoSessionRoles, domain.LadoSessionJudge) || domain.LadoSessionJudge.Valid() {
		t.Fatal("the judge role reached the timings' roles")
	}
}

// The stats count the period's checks by verdict and rating, time the
// judges and add up their cost; a check whose judge AO no longer has has no
// known cost.
func TestCompletionStatsOfAPeriod(t *testing.T) {
	f := newFakeStore()
	u := fakeUsage{"judge-1": usageOf(100_000_000, 10, 0, 1), "judge-2": usageOf(200_000_000, 20, 0, 2), "judge-3": usageOf(300_000_000, 30, 0, 3)}
	cs := &completionUsageStore{fakeStore: f, checks: judgedChecks()}
	svc := New(Deps{Store: cs, Usage: u, Log: quietLog()})
	got, err := svc.CompletionStats(context.Background(), t0)
	if err != nil {
		t.Fatalf("CompletionStats: %v", err)
	}
	if got.Checks != 3 || got.Judged != 2 || got.Complete != 1 || got.Incomplete != 1 || got.IncompleteAgree != 1 || got.Agree != 1 {
		t.Errorf("counts = %+v", got)
	}
	if got.JudgeMax != 10*time.Minute || got.JudgeMedian != 7*time.Minute {
		t.Errorf("judge times = median %s max %s, want 7m and 10m", got.JudgeMedian, got.JudgeMax)
	}
	if got.CostNanos != 600_000_000 || got.PricedChecks != 2 || got.CostAverageNanos != 300_000_000 {
		t.Errorf("cost = %d over %d checks (mean %d), want 0.6 over 2", got.CostNanos, got.PricedChecks, got.CostAverageNanos)
	}
	later, err := svc.CompletionStats(context.Background(), t0.Add(5*time.Hour))
	if err != nil || later.Checks != 2 {
		t.Fatalf("stats since 5h = %+v, %v; want the two later checks", later, err)
	}
	// Without the checks' store there is nothing to count.
	empty, err := New(Deps{Store: f, Usage: u, Log: quietLog()}).CompletionStats(context.Background(), t0)
	if err != nil || empty.Checks != 0 {
		t.Fatalf("stats without checks = %+v, %v", empty, err)
	}
}
