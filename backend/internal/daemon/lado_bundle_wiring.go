package daemon

// LADO fork: wiring of approval bundles (issue #141,
// docs/LJY-PRD/adr/0021-approval-bundles.md): an orchestrator proposes the
// order of several approvals, the developer approves the items they keep
// from the chat card with one presence proof, and the dispatcher starts each
// task only after the tasks it waits for merged.

import (
	"log/slog"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladobundle"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladolanguage"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoqueue"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var (
	_ controllers.LadoBundleService = (*ladobundle.Service)(nil)
	_ ladobundle.Store              = (*sqlite.Store)(nil)
	_ ladobundle.Tasks              = (*ladotask.Service)(nil)
	// The dispatcher's notice of a failed predecessor or a wait cycle
	// follows the response language (#116).
	_ ladoqueue.Language = ladolanguage.File{}
)

// wireLadoBundles builds the approval bundle service over the tasks
// service, which approves each item with the checks of a single approval.
func wireLadoBundles(store *sqlite.Store, tasks *ladotask.Service, log *slog.Logger) *ladobundle.Service {
	return ladobundle.New(ladobundle.Deps{Store: store, Tasks: tasks, Log: log})
}
