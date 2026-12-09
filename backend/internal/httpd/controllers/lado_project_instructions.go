package controllers

import (
	"context"
	"net/http"

	"github.com/aoagents/agent-orchestrator/backend/internal/access"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
)

// LadoInstructionsGuard decides whether an agent may change a project's
// standing instructions: in a LADO mode project it refuses with
// LADO_INSTRUCTIONS_REQUIRE_USER (#138, docs/LJY-PRD/TDD.md §1.2).
type LadoInstructionsGuard interface {
	AuthorizeInstructionsChange(ctx context.Context, projectID domain.ProjectID) error
}

// ladoAgentCaller reports a request sent by an agent: a call through an AO
// session's MCP server or CLI (caller header, see fromAgent), or one the
// access gate let in as a session or an agent token (AO_TOKEN outside a
// session). The desktop app and remote devices are people, as in
// telemetryCaller. Like fromAgent this stops an agent changing its own rules
// through the normal clients; it is not a boundary against arbitrary local
// processes.
func ladoAgentCaller(r *http.Request) bool {
	if fromAgent(r) {
		return true
	}
	switch access.CallerFrom(r.Context()).Kind {
	case access.CallerSession, access.CallerToken:
		return true
	}
	return false
}

// refuseAgentInstructionsChange writes the guard's refusal and reports true
// when an agent's request would change the instructions of a LADO mode
// project. It asks changed, which may read the stored project, only for an
// agent's request with a guard that refuses, so people's saves cost nothing
// more. A nil guard leaves the routes as upstream has them.
func (c *ProjectsController) refuseAgentInstructionsChange(w http.ResponseWriter, r *http.Request, id domain.ProjectID, changed func() (bool, error)) bool {
	if c.LadoInstructions == nil || !ladoAgentCaller(r) {
		return false
	}
	refusal := c.LadoInstructions.AuthorizeInstructionsChange(r.Context(), id)
	if refusal == nil {
		return false
	}
	if changed != nil {
		ok, err := changed()
		if err != nil {
			envelope.WriteError(w, r, err)
			return true
		}
		if !ok {
			return false
		}
	}
	envelope.WriteError(w, r, refusal)
	return true
}

// refuseAgentConfigRulesChange is refuseAgentInstructionsChange for the two
// routes that store a whole project config: it refuses only when cfg changes
// an instruction field.
func (c *ProjectsController) refuseAgentConfigRulesChange(w http.ResponseWriter, r *http.Request, cfg domain.ProjectConfig) bool {
	id := projectID(r)
	return c.refuseAgentInstructionsChange(w, r, id, c.instructionsChangedBy(r.Context(), id, cfg))
}

// instructionsChangedBy reports whether storing cfg as the project's whole
// config would change its instruction fields. A project whose config did not
// load counts as changed, failing closed.
func (c *ProjectsController) instructionsChangedBy(ctx context.Context, id domain.ProjectID, cfg domain.ProjectConfig) func() (bool, error) {
	return func() (bool, error) {
		got, err := c.Mgr.Get(ctx, id)
		if err != nil {
			return false, err
		}
		if got.Project == nil {
			return true, nil
		}
		var stored domain.ProjectConfig
		if got.Project.Config != nil {
			stored = *got.Project.Config
		}
		return stored.AgentRules != cfg.AgentRules ||
			stored.AgentRulesFile != cfg.AgentRulesFile ||
			stored.OrchestratorRules != cfg.OrchestratorRules ||
			stored.OrchestratorRulesFile != cfg.OrchestratorRulesFile, nil
	}
}
