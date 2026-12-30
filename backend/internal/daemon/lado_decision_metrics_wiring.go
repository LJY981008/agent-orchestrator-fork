package daemon

// LADO fork: wiring of the decision metrics (issue #280).

import (
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladodecision"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var (
	_ controllers.LadoDecisionMetricsService = (*ladodecision.Service)(nil)
	_ ladodecision.Store                     = (*sqlite.Store)(nil)
)

// wireLadoDecisionMetrics builds the metrics over the existing records. Days
// split at the daemon's local midnight.
func wireLadoDecisionMetrics(store *sqlite.Store) *ladodecision.Service {
	return ladodecision.New(ladodecision.Deps{Store: store})
}
