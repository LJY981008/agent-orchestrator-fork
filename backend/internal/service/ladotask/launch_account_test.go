package ladotask

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoknowledge"
)

// movedTo is the registered account the fake picks while the default
// account is at its limit (#161).
const movedTo = "acct-2"

// claudeStage is a Claude Code stage setting with model alone.
func claudeStage(model string) domain.LadoStageAgent {
	return domain.LadoStageAgent{Harness: domain.HarnessClaudeCode, Model: model}
}

// requireAccounts checks a start's audit payload: with moved it names the
// account the worker started on and the limited default account; without,
// neither, as before #161.
func requireAccounts(t *testing.T, action string, payload map[string]any, moved bool) {
	t.Helper()
	account, hasAccount := payload["account"]
	limited, hasLimited := payload["limitedAccount"]
	switch {
	case moved && (account != "claude:"+movedTo || limited != "claude:device-claude"):
		t.Fatalf("%s payload %v, want account claude:%s and limitedAccount claude:device-claude", action, payload, movedTo)
	case !moved && (hasAccount || hasLimited):
		t.Fatalf("%s payload %v names accounts on the default account", action, payload)
	}
}

// limitsFor is a fake whose default account is at its limit with another
// account to start on when moved, and has no limit otherwise.
func limitsFor(now time.Time, moved bool) *fakeLimits {
	limits := &fakeLimits{account: movedTo}
	if moved {
		limits.resetAt = now.Add(24 * time.Hour)
	}
	return limits
}

// The designer and the critic are checked with their own stages' models and
// start on the account the check picked, at once; their start events name
// both accounts. On the default account they start as before.
func TestPlanWorkersStartOnThePickedAccount(t *testing.T) {
	for _, moved := range []bool{true, false} {
		t.Run(map[bool]string{true: "default account limited", false: "no limit"}[moved], func(t *testing.T) {
			pf := newPlanFixture(t)
			ctx := context.Background()
			pf.setStageAgents(t, pf.task.ProjectID, domain.LadoStageAgents{
				domain.LadoStagePlan: claudeStage("fable"), domain.LadoStageCritic: claudeStage("haiku"),
			})
			limits := limitsFor(pf.now, moved)
			pf.svc.deps.AccountLimits = limits
			req := pf.requestAndStart(t, PlanRequestInput{TaskID: pf.task.ID})
			if req.WaitingReason != "" {
				t.Fatalf("request = %+v, want its designer started", req)
			}
			designer := pf.designer(t, req.ID)
			pf.now = pf.now.Add(10 * time.Minute)
			pf.submit(t, req.ID, designer, pf.workerPlan("issue", "", "backend/a/**", "backend/b/**", "frontend/**", "docs/**"), true)
			pf.svc.DrivePlanWorkers(ctx)

			want := map[bool]string{true: movedTo, false: ""}[moved]
			spawns := pf.sessions.spawns()
			if len(spawns) != 2 {
				t.Fatalf("%d spawns, want the designer and a critic", len(spawns))
			}
			for i, model := range []string{"fable", "haiku"} {
				if spawns[i].AgentAccountID != want || spawns[i].AgentConfig.Model != model || spawns[i].Harness != domain.HarnessClaudeCode {
					t.Fatalf("spawn %d = %+v, want claude-code %s on account %q", i, spawns[i], model, want)
				}
			}
			if asks := limits.asks(); !slices.Contains(asks, "fable") || !slices.Contains(asks, "haiku") {
				t.Fatalf("asked about models %v, want the plan stage's fable and the critic stage's haiku", asks)
			}
			for _, action := range []string{"plan_worker.started", "plan_worker.critic_spawned"} {
				payloads := pf.auditPayloads(t, action)
				if len(payloads) != 1 {
					t.Fatalf("%d %s events, want one", len(payloads), action)
				}
				requireAccounts(t, action, payloads[0], moved)
			}
		})
	}
}

// A completion judge is checked with the completion stage's model and starts
// on the picked account; its start event names both accounts only then.
func TestACompletionJudgeStartsOnThePickedAccount(t *testing.T) {
	for _, moved := range []bool{true, false} {
		t.Run(map[bool]string{true: "default account limited", false: "no limit"}[moved], func(t *testing.T) {
			cf := newCompletionFixture(t, domain.LadoCompletionObserve, taskEpoch.Add(-time.Hour))
			cf.git.set(cf.workspace, sha('1'), "backend/x.go")
			cf.setStageAgents(t, cf.task.ProjectID, domain.LadoStageAgents{domain.LadoStageCompletion: claudeStage("sonnet")})
			cf.done(t, "S1: route in backend/login.go. T1: go test ./... passed.")
			limits := limitsFor(cf.now, moved)
			cf.svc.deps.AccountLimits = limits
			cf.drive(t)

			check := cf.last(t)
			if check.State != domain.LadoCompletionJudging || check.JudgeSessionID == "" {
				t.Fatalf("check = %+v, want its judge started", check)
			}
			spawns := cf.sessions.spawns()
			judge := spawns[len(spawns)-1]
			want := map[bool]string{true: movedTo, false: ""}[moved]
			if judge.ClientRequestID != domain.LadoJudgeClientRequestID(check.ID, 1) || judge.AgentAccountID != want || judge.AgentConfig.Model != "sonnet" {
				t.Fatalf("judge spawn = %+v, want sonnet on account %q", judge, want)
			}
			if asks := limits.asks(); !slices.Equal(asks, []string{"sonnet"}) {
				t.Fatalf("asked about models %v, want the completion stage's sonnet", asks)
			}
			payloads := cf.auditPayloads(t, domain.LadoCompletionAuditJudgeSpawned)
			if len(payloads) != 1 {
				t.Fatalf("%d judge spawn events, want one", len(payloads))
			}
			requireAccounts(t, domain.LadoCompletionAuditJudgeSpawned, payloads[0], moved)
		})
	}
}

// A knowledge gardener is checked with the garden stage's model and starts
// on the picked account.
func TestAGardenerStartsOnThePickedAccount(t *testing.T) {
	pf, gardens := newGardenFixture(t)
	pf.setStageAgents(t, "demo", domain.LadoStageAgents{
		domain.LadoStagePlan: claudeStage("fable"), domain.LadoStageGarden: claudeStage("haiku"),
	})
	limits := limitsFor(pf.now, true)
	pf.svc.deps.AccountLimits = limits
	gardens.due["demo"] = ladoknowledge.GardenTriggerStaleCount
	pf.svc.DriveKnowledgeGardens(context.Background())

	spawns := pf.sessions.spawns()
	if len(spawns) != 1 || spawns[0].AgentAccountID != movedTo || spawns[0].AgentConfig.Model != "haiku" {
		t.Fatalf("spawns = %+v, want the gardener on %s with haiku", spawns, movedTo)
	}
	if asks := limits.asks(); !slices.Equal(asks, []string{"haiku"}) {
		t.Fatalf("asked about models %v, want the garden stage's haiku", asks)
	}
}

// A self-watch analysis session is checked with the plan stage's model it
// runs and starts on the picked account.
func TestASelfAnalystStartsOnThePickedAccount(t *testing.T) {
	pf, analyses, _ := newSelfAnalystFixture(t)
	pf.setStageAgents(t, "demo", domain.LadoStageAgents{
		domain.LadoStagePlan: claudeStage("fable"), domain.LadoStageCritic: claudeStage("haiku"),
	})
	limits := limitsFor(pf.now, true)
	pf.svc.deps.AccountLimits = limits
	startSelfAnalyst(t, pf, analyses, 7)

	spawns := pf.sessions.spawns()
	if len(spawns) != 1 || spawns[0].AgentAccountID != movedTo || spawns[0].AgentConfig.Model != "fable" {
		t.Fatalf("spawns = %+v, want the analysis session on %s with fable", spawns, movedTo)
	}
	if asks := limits.asks(); !slices.Equal(asks, []string{"fable"}) {
		t.Fatalf("asked about models %v, want the plan stage's fable", asks)
	}
}
