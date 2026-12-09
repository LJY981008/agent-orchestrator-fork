package ladoproject

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// InstructionsRequireUserCode is the error code an agent gets when it tries to
// change the standing instructions of a LADO mode project (#138).
const InstructionsRequireUserCode = "LADO_INSTRUCTIONS_REQUIRE_USER"

// AuthorizeInstructionsChange decides whether an agent may change the
// project's standing instructions (AO's worker and orchestrator rules). In a
// LADO mode project rules change only through a person in the app, so it
// refuses with LADO_INSTRUCTIONS_REQUIRE_USER; elsewhere it allows. Settings
// it cannot read refuse with that error, as the worker gate fails closed.
// The caller decides who is an agent; a nil service allows, as LADO is not
// wired.
func (s *Service) AuthorizeInstructionsChange(ctx context.Context, projectID domain.ProjectID) error {
	if s == nil {
		return nil
	}
	settings, err := s.Settings(ctx, projectID)
	if err != nil {
		return err
	}
	if !settings.LadoMode {
		return nil
	}
	return apierr.Forbidden(InstructionsRequireUserCode,
		"This is a LADO project: its instructions and rules change only by a person in the Orchestrator app "+
			"(project settings → Instructions, or LADO rules). Ask the user to make the change there.")
}
