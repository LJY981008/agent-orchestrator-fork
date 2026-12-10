package daemon

// LADO fork: wiring of an automation's LADO settings, its access and extra
// allowances (issue #135).

import (
	"log/slog"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoautomation"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var (
	_ controllers.LadoAutomationService = (*ladoautomation.Service)(nil)
	_ ladoautomation.Store              = (*sqlite.Store)(nil)
)

// wireLadoAutomations builds the automation settings service over AO's
// automation rows and LADO's tables in the same store.
func wireLadoAutomations(store *sqlite.Store, log *slog.Logger) *ladoautomation.Service {
	return ladoautomation.New(ladoautomation.Deps{Store: store, Log: log})
}
