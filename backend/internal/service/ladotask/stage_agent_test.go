package ladotask

import (
	"context"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// StageAgent gives what a project's stage worker would spawn with: the
// stage's project setting, else the global one, else the orchestrator's.
func TestStageAgentFollowsTheProjectStage(t *testing.T) {
	pf := newPlanFixture(t)
	ctx := context.Background()

	harness, cfg, err := pf.svc.StageAgent(ctx, pf.task.ProjectID, domain.LadoStagePlan)
	want := ports.AgentConfig{Model: "opus", Effort: "high", Permissions: domain.PermissionModeAuto}
	if err != nil || harness != domain.HarnessClaudeCode || cfg != want {
		t.Fatalf("StageAgent with no settings = %s, %+v, %v; want claude-code %+v", harness, cfg, err, want)
	}

	pf.setStageAgents(t, pf.task.ProjectID, domain.LadoStageAgents{
		domain.LadoStagePlan: {Harness: domain.HarnessClaudeCode, Model: "sonnet", Effort: "low"},
	})
	harness, cfg, err = pf.svc.StageAgent(ctx, pf.task.ProjectID, domain.LadoStagePlan)
	want = ports.AgentConfig{Model: "sonnet", Effort: "low", Permissions: domain.PermissionModeAuto}
	if err != nil || harness != domain.HarnessClaudeCode || cfg != want {
		t.Fatalf("StageAgent with a project setting = %s, %+v, %v; want claude-code %+v", harness, cfg, err, want)
	}
}
