package settings

import (
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// ladoOrchestratorMode is the only orchestrator mode the LADO fork runs.
//
// Orchestrator V2 changes the orchestrator's prompt, how workers report and who
// starts workers, and LADO's plans, queue and gates know only V1. The setting is
// one for the whole app, so it is pinned here, where every reader asks, and not
// in the app: a value V2 saved by another build must not turn it on either.
const ladoOrchestratorMode = domain.OrchestratorModeV1

// errLadoOrchestratorV2 refuses switching to Orchestrator V2.
var errLadoOrchestratorV2 = apierr.Conflict("LADO_ORCHESTRATOR_V2_UNSUPPORTED",
	"Orchestrator V2 is not available in this build: LADO supports Orchestrator V1 only.", nil)
