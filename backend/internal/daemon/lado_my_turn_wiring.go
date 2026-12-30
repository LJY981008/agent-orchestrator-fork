package daemon

// LADO fork: wiring of the turn verdicts and the "my turn" list (issue #280).

import (
	"log/slog"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoask"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladodbchange"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladomergeverdict"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoturn"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var (
	_ controllers.LadoMyTurnService = (*ladoturn.Service)(nil)
	_ ladoturn.Store                = (*sqlite.Store)(nil)
	_ ladoturn.Tasks                = (*ladotask.Service)(nil)
	_ ladoturn.Asks                 = (*ladoask.Service)(nil)
	_ ladoturn.DBChanges            = (*ladodbchange.Service)(nil)
	_ ladoturn.MergeVerdicts        = (*ladomergeverdict.Service)(nil)
)

// wireLadoMyTurn builds the turn service over the facts the task, Ask,
// database change and merge verdict services already work out.
func wireLadoMyTurn(store *sqlite.Store, tasks *ladotask.Service, asks *ladoask.Service, dbChanges *ladodbchange.Service, merge *ladomergeverdict.Service, log *slog.Logger) *ladoturn.Service {
	return ladoturn.New(ladoturn.Deps{
		Store:     store,
		Tasks:     tasks,
		Asks:      asks,
		DBChanges: dbChanges,
		Merge:     merge,
		Log:       log,
	})
}
