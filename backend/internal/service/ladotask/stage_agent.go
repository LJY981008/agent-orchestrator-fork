package ladotask

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// StageAgent is the agent, model and effort a project's stage runs with:
// what a plan worker of that stage would spawn with (issue #103). LADO's
// background calls outside a session read it, so a rule proposal run uses
// the plan stage's model (issue #125).
func (s *Service) StageAgent(ctx context.Context, projectID domain.ProjectID, stage domain.LadoStage) (domain.AgentHarness, ports.AgentConfig, error) {
	worker, err := s.projectAgent(ctx, projectID, stage)
	if err != nil {
		return "", ports.AgentConfig{}, err
	}
	return worker.Harness, worker.Config, nil
}
