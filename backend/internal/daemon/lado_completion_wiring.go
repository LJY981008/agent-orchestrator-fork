package daemon

// LADO fork: the completion checks (issue #122,
// docs/LJY-PRD/adr/0016-completion-check.md). Each LADO service finds the
// completion checks by a type assertion on the store it already has, and the
// completion routes find their services by a type assertion on the task and
// usage services, so a signature mismatch would only turn completion off at
// run time. These assertions turn it into a build failure instead. They live
// here because the services cannot import the store or the controllers.
//
// The rest of the wiring is in lado_wiring.go: the gate reads the checks
// (SetCompletions) and the judge loop's notice follows the response
// language. The judge loop starts its sessions through the plan workers'
// PlanSessions and reads workers' folders with the system git; the routes
// verify presence with the controller's LadoPresence.

import (
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladogate"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoqueue"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladousage"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoverify"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladowatch"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var (
	_ ladotask.CompletionStore   = (*sqlite.Store)(nil)
	_ ladoqueue.CompletionStore  = (*sqlite.Store)(nil)
	_ ladoverify.CompletionStore = (*sqlite.Store)(nil)
	_ ladowatch.CompletionStore  = (*sqlite.Store)(nil)
	_ ladousage.CompletionStore  = (*sqlite.Store)(nil)
	_ ladogate.Completions       = (*sqlite.Store)(nil)

	_ controllers.LadoCompletionService      = (*ladotask.Service)(nil)
	_ controllers.LadoCompletionStatsService = (*ladousage.Service)(nil)
)
