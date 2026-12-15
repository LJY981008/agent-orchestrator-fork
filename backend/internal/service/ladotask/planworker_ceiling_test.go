package ladotask

import (
	"context"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoknowledge"
)

// The designer and the critic run in the rules' permission ceiling (#171),
// never above it: Chat's read-only start, not the mode, keeps them
// read-only.
func TestPlanWorkersRunInTheRulesCeiling(t *testing.T) {
	for _, ceiling := range []domain.PermissionMode{domain.PermissionModeBypassPermissions, domain.PermissionModeAcceptEdits} {
		t.Run(string(ceiling), func(t *testing.T) {
			pf := newPlanFixture(t)
			ctx := context.Background()
			pf.policy.setCeiling(ceiling, nil)
			req := pf.requestAndStart(t, PlanRequestInput{TaskID: pf.task.ID})
			designer := pf.designer(t, req.ID)
			pf.now = pf.now.Add(10 * time.Minute)
			pf.submit(t, req.ID, designer, pf.workerPlan("issue", "", "backend/a/**", "backend/b/**", "frontend/**", "docs/**"), true)
			pf.svc.DrivePlanWorkers(ctx)

			spawns := pf.sessions.spawns()
			if len(spawns) != 2 {
				t.Fatalf("%d spawns, want the designer and a critic", len(spawns))
			}
			for i, role := range []string{"designer", "critic"} {
				if got := spawns[i].AgentConfig.Permissions; got != ceiling {
					t.Errorf("%s runs in %q, want the rules' ceiling %q", role, got, ceiling)
				}
			}
		})
	}
}

// A plan worker whose ceiling LADO cannot read waits for a later pass: no
// spawn, and the request does not fail.
func TestPlanWorkerWaitsWhenTheCeilingCannotBeRead(t *testing.T) {
	pf := newPlanFixture(t)
	ctx := context.Background()
	pf.policy.setCeiling("", errors.New("database is locked"))
	req := pf.requestAndStart(t, PlanRequestInput{TaskID: pf.task.ID})
	if spawns := pf.sessions.spawns(); len(spawns) != 0 {
		t.Fatalf("%d spawns without the ceiling, want none", len(spawns))
	}
	if !req.FailedAt.IsZero() || req.WorkerAttempts != 0 || req.WorkerSession() != "" {
		t.Fatalf("request = %+v, want it waiting", req)
	}
	// Once the rules read again the designer starts in their ceiling.
	pf.policy.setCeiling(domain.PermissionModeBypassPermissions, nil)
	pf.svc.DrivePlanWorkers(ctx)
	spawns := pf.sessions.spawns()
	if len(spawns) != 1 || spawns[0].AgentConfig.Permissions != domain.PermissionModeBypassPermissions {
		t.Fatalf("spawns = %+v, want the designer in bypass-permissions", spawns)
	}
	if got := pf.request(t, req.ID); !got.FailedAt.IsZero() {
		t.Fatalf("request = %+v, want it not failed", got)
	}
}

// A ceiling the rules cannot hold, such as default, is a read error too.
func TestPlanWorkerModeRefusesAModeThatIsNoCeiling(t *testing.T) {
	pf := newPlanFixture(t)
	pf.policy.setCeiling(domain.PermissionModeDefault, nil)
	worker, err := pf.svc.planAgent(context.Background(), pf.task, domain.LadoStagePlan)
	var stageErr planStageReadError
	if !errors.As(err, &stageErr) || worker.Config.Permissions != "" || worker.Harness != domain.HarnessClaudeCode || worker.Config.Model != "opus" {
		t.Fatalf("planAgent = %+v, %v; want a read error that keeps the agent", worker, err)
	}
}

// The gardener runs in the rules' ceiling too, and a reconnect that cannot
// read it still records the agent it found.
func TestGardenerRunsInTheRulesCeiling(t *testing.T) {
	pf, gardens := newGardenFixture(t)
	ctx := context.Background()
	pf.policy.setCeiling(domain.PermissionModeBypassPermissions, nil)
	gardens.request(t, "demo")
	pf.svc.DriveKnowledgeGardens(ctx)
	spawns := pf.sessions.spawns()
	if len(spawns) != 1 || spawns[0].AgentConfig.Permissions != domain.PermissionModeBypassPermissions {
		t.Fatalf("spawns = %+v, want the gardener in bypass-permissions", spawns)
	}
	gardens.finish("demo")
	pf.svc.DriveKnowledgeGardens(ctx)

	// Without the ceiling a new gardener waits.
	pf.policy.setCeiling("", errors.New("database is locked"))
	run := gardens.request(t, "demo")
	pf.svc.DriveKnowledgeGardens(ctx)
	if got := gardens.activeRun(t, "demo"); got.SessionID != "" || got.Attempts != 0 || len(pf.sessions.spawns()) != 1 {
		t.Fatalf("run = %+v, %d spawns; want the gardener waiting", got, len(pf.sessions.spawns()))
	}

	// A session AO started for the run's last attempt is the run's, and
	// the agent it records is not empty.
	cfg := ports.SpawnConfig{ProjectID: "demo", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode}
	cfg.ClientRequestID = domain.LadoGardenerClientRequestID("demo", run.ID, 1)
	cfg.ClientRequestHash = domain.LadoGardenerHash(cfg.ClientRequestID)
	session, _, _, _ := pf.sessions.Spawn(ctx, cfg)
	if _, err := gardens.BeginGardenAttempt(ctx, "demo", run.ID); err != nil {
		t.Fatal(err)
	}
	recorded := len(gardens.agents)
	pf.svc.DriveKnowledgeGardens(ctx)
	if got := gardens.activeRun(t, "demo"); got.SessionID != string(session.ID) {
		t.Fatalf("run = %+v, want the started session taken", got)
	}
	if len(gardens.agents) != recorded+1 {
		t.Fatalf("recorded agents = %+v, want one more", gardens.agents)
	}
	if agent := gardens.agents[recorded]; agent.Harness != string(domain.HarnessClaudeCode) || agent.Model == "" ||
		agent.ModelSource == "" || agent == (ladoknowledge.GardenAgent{}) {
		t.Fatalf("recorded agent = %+v, want the plan stage's agent", agent)
	}
}
