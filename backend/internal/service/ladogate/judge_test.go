package ladogate_test

import (
	"context"
	"errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladogate"
)

// fakeCompletions holds completion checks by id.
type fakeCompletions struct {
	checks map[domain.LadoCompletionCheckID]domain.LadoCompletionCheck
	err    error
	asked  *[]domain.LadoCompletionCheckID
}

func (f fakeCompletions) LadoCompletionCheck(_ context.Context, id domain.LadoCompletionCheckID) (domain.LadoCompletionCheck, bool, error) {
	if f.asked != nil {
		*f.asked = append(*f.asked, id)
	}
	if f.err != nil {
		return domain.LadoCompletionCheck{}, false, f.err
	}
	c, ok := f.checks[id]
	return c, ok, nil
}

func judgeSpawn(project domain.ProjectID, check domain.LadoCompletionCheckID, attempt int) ports.SpawnConfig {
	id := domain.LadoJudgeClientRequestID(check, attempt)
	return ports.SpawnConfig{ProjectID: project, Kind: domain.KindWorker, ClientRequestID: id, ClientRequestHash: domain.LadoCompletionJudgeHash(id)}
}

// A completion judge's client request id is LADO's: it starts a worker only
// while the check is judging that very attempt and has no judge session for
// it yet, in the project of the check's task, and never otherwise (#122).
func TestAuthorizeSpawnGrantsJudgesOnlyToLADO(t *testing.T) {
	ctx := context.Background()
	checks := fakeCompletions{checks: map[domain.LadoCompletionCheckID]domain.LadoCompletionCheck{
		"lado-completion-a": {ID: "lado-completion-a", TaskID: "task-1", State: domain.LadoCompletionJudging, Attempts: 2},
		"lado-completion-w": {ID: "lado-completion-w", TaskID: "task-1", State: domain.LadoCompletionWaiting, Attempts: 0},
		"lado-completion-s": {ID: "lado-completion-s", TaskID: "task-1", State: domain.LadoCompletionJudging, Attempts: 1, JudgeSessionID: "judge-1"},
		"lado-completion-c": {ID: "lado-completion-c", TaskID: "task-1", State: domain.LadoCompletionComplete, Attempts: 1},
		"lado-completion-x": {ID: "lado-completion-x", TaskID: "task-gone", State: domain.LadoCompletionJudging, Attempts: 1},
	}}
	executions := fakeExecutions{tasks: map[domain.LadoTaskID]domain.LadoTask{"task-1": {ID: "task-1", ProjectID: "lado"}}}
	gate := func(completions ladogate.Completions) *ladogate.Gate {
		g := ladogate.New(ladoProject(), fakeSessions{}, fakeGrants{}, fakePolicies{}, executions)
		if completions != nil {
			g.SetCompletions(completions)
		}
		return g
	}
	var asked []domain.LadoCompletionCheckID
	withAsk := checks
	withAsk.asked = &asked
	if err := gate(withAsk).AuthorizeSpawn(ctx, judgeSpawn("lado", "lado-completion-a", 2)); err != nil {
		t.Fatalf("the judge LADO starts = %v", err)
	}
	if len(asked) != 1 || asked[0] != "lado-completion-a" {
		t.Fatalf("asked %v, want lado-completion-a", asked)
	}

	wrongHash := judgeSpawn("lado", "lado-completion-a", 2)
	wrongHash.ClientRequestHash = "x"
	gardenerHash := judgeSpawn("lado", "lado-completion-a", 2)
	gardenerHash.ClientRequestHash = domain.LadoGardenerHash(gardenerHash.ClientRequestID)
	orchestrator := judgeSpawn("lado", "lado-completion-a", 2)
	orchestrator.Kind = domain.KindOrchestrator
	noProject := judgeSpawn("lado", "lado-completion-a", 2)
	noProject.ProjectID = ""
	malformed := func(id string) ports.SpawnConfig {
		return ports.SpawnConfig{ProjectID: "lado", Kind: domain.KindWorker, ClientRequestID: id, ClientRequestHash: domain.LadoCompletionJudgeHash(id)}
	}
	refused := map[string]struct {
		gate *ladogate.Gate
		cfg  ports.SpawnConfig
	}{
		"no completion reads":    {gate(nil), judgeSpawn("lado", "lado-completion-a", 2)},
		"unknown check":          {gate(checks), judgeSpawn("lado", "lado-completion-z", 1)},
		"another attempt":        {gate(checks), judgeSpawn("lado", "lado-completion-a", 1)},
		"next attempt":           {gate(checks), judgeSpawn("lado", "lado-completion-a", 3)},
		"waiting check":          {gate(checks), judgeSpawn("lado", "lado-completion-w", 1)},
		"session recorded":       {gate(checks), judgeSpawn("lado", "lado-completion-s", 1)},
		"judged check":           {gate(checks), judgeSpawn("lado", "lado-completion-c", 1)},
		"task not found":         {gate(checks), judgeSpawn("lado", "lado-completion-x", 1)},
		"another project":        {gate(checks), judgeSpawn("plain", "lado-completion-a", 2)},
		"no project":             {gate(checks), noProject},
		"wrong hash":             {gate(checks), wrongHash},
		"gardener hash":          {gate(checks), gardenerHash},
		"orchestrator kind":      {gate(checks), orchestrator},
		"no attempt":             {gate(checks), malformed("lado:judge/lado-completion-a")},
		"attempt zero":           {gate(checks), malformed("lado:judge/lado-completion-a/0")},
		"extra segment":          {gate(checks), malformed("lado:judge/lado-completion-a/x/2")},
		"bare prefix":            {gate(checks), malformed("lado:judge/")},
		"leading zero attempt":   {gate(checks), malformed("lado:judge/lado-completion-a/02")},
		"empty check id segment": {gate(checks), malformed("lado:judge//2")},
	}
	for name, tc := range refused {
		var apiErr *apierr.Error
		if err := tc.gate.AuthorizeSpawn(ctx, tc.cfg); !errors.As(err, &apiErr) || apiErr.Code != "LADO_JUDGE_REQUIRED" {
			t.Errorf("%s = %v, want LADO_JUDGE_REQUIRED", name, err)
		}
	}

	readErr := errors.New("disk")
	if err := gate(fakeCompletions{err: readErr}).AuthorizeSpawn(ctx, judgeSpawn("lado", "lado-completion-a", 2)); !errors.Is(err, readErr) {
		t.Fatalf("a failed check read = %v, want it refused with the error", err)
	}
	taskErr := ladogate.New(ladoProject(), fakeSessions{}, fakeGrants{}, fakePolicies{}, fakeExecutions{err: readErr})
	taskErr.SetCompletions(checks)
	if err := taskErr.AuthorizeSpawn(ctx, judgeSpawn("lado", "lado-completion-a", 2)); !errors.Is(err, readErr) {
		t.Fatalf("a failed task read = %v, want it refused with the error", err)
	}
}

// A judge's id never passes as a dispatcher's, a plan worker's or a
// gardener's, and their ids never pass as a judge's: each gate path refuses
// with its own code.
func TestJudgeAndOtherLadoIDsDoNotCross(t *testing.T) {
	ctx := context.Background()
	checks := fakeCompletions{checks: map[domain.LadoCompletionCheckID]domain.LadoCompletionCheck{
		"lado-completion-a": {ID: "lado-completion-a", TaskID: "task-1", State: domain.LadoCompletionJudging, Attempts: 1},
	}}
	executions := fakeExecutions{tasks: map[domain.LadoTaskID]domain.LadoTask{"task-1": {ID: "task-1", ProjectID: "lado"}}}
	g := ladogate.New(ladoProject(), fakeSessions{}, fakeGrants{}, fakePolicies{}, executions)
	g.SetCompletions(checks)
	g.SetGardens(fakeGardens{granted: map[string]bool{"lado/lado-completion-a/1": true}})

	garden := domain.LadoGardenerClientRequestID("lado", "lado-completion-a", 1)
	var apiErr *apierr.Error
	if err := g.AuthorizeSpawn(ctx, ports.SpawnConfig{ProjectID: "lado", Kind: domain.KindWorker, ClientRequestID: garden,
		ClientRequestHash: domain.LadoCompletionJudgeHash(garden)}); !errors.As(err, &apiErr) || apiErr.Code != "LADO_GARDENER_REQUIRED" {
		t.Fatalf("a gardener id with a judge hash = %v, want LADO_GARDENER_REQUIRED", err)
	}
	plan := domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleCritic, 1)
	if err := g.AuthorizeSpawn(ctx, ports.SpawnConfig{ProjectID: "lado", Kind: domain.KindWorker, ClientRequestID: plan,
		ClientRequestHash: domain.LadoCompletionJudgeHash(plan)}); !errors.As(err, &apiErr) || apiErr.Code != "LADO_PLAN_WORKER_REQUIRED" {
		t.Fatalf("a plan worker id with a judge hash = %v, want LADO_PLAN_WORKER_REQUIRED", err)
	}
	if err := g.AuthorizeSpawn(ctx, judgeSpawn("lado", "lado-completion-a", 1)); err != nil {
		t.Fatalf("the judge = %v", err)
	}
}

// A judge runs read-only in the rules' ceiling at most, as a plan worker and a
// gardener do: its turns cannot ask for more and it keeps its agent and
// interface. A malformed judge id is no read-only session.
func TestJudgesStayAtTheRulesCeilingAndReadOnly(t *testing.T) {
	ctx := context.Background()
	sessions := fakeSessions{records: map[domain.SessionID]domain.SessionRecord{
		"judge-1": {ID: "judge-1", ProjectID: "lado", Kind: domain.KindWorker, ClientRequestID: domain.LadoJudgeClientRequestID("lado-completion-a", 1)},
		"fake-1":  {ID: "fake-1", ProjectID: "lado", Kind: domain.KindWorker, ClientRequestID: "lado:judge/lado-completion-a"},
	}}
	g := ladogate.New(ladoProject(), sessions, fakeGrants{}, fakePolicies{}, fakeExecutions{})
	g.SetCeilings(fakeCeilings{ceiling: domain.PermissionModeAuto})
	if !g.ReadOnlySession(ctx, "judge-1") {
		t.Fatal("a judge is not read-only")
	}
	if g.ReadOnlySession(ctx, "fake-1") {
		t.Fatal("a malformed judge id is read-only")
	}
	turn, err := g.ClampTurnSettings(ctx, "judge-1", ports.ChatTurnSettings{Approval: domain.PermissionModeBypassPermissions})
	if err != nil || turn.Approval != domain.PermissionModeAuto {
		t.Fatalf("a judge's bypass turn under an auto ceiling = %+v, %v; want auto", turn, err)
	}
	var apiErr *apierr.Error
	if err := g.AuthorizeExecutionChange(ctx, "judge-1"); !errors.As(err, &apiErr) || apiErr.Code != "LADO_EXECUTION_FIXED" {
		t.Fatalf("switching a judge's agent = %v", err)
	}
}
