package daemon

// LADO fork: wiring of the upstream sync (issue #136,
// docs/LJY-PRD/adr/0018-upstream-sync.md). The settings and the periodic
// check are service/ladoupstream's: it opens a sync issue and task through
// LADO's task service and tells the orchestrator through the notice outbox
// that service/ladonotify delivers. The verification reads the same settings
// to leave upstream commits out of commit_messages (service/ladoverify), and
// AO's merge asks the verification for the merge method of a merge that names
// none (ports.LadoMergeMethodAdvisor), so an upstream sync PR merges with a
// merge commit.

import (
	"log/slog"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoupstream"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoverify"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var (
	_ controllers.LadoUpstreamSyncService = (*ladoupstream.Service)(nil)
	_ ladoupstream.Store                  = (*sqlite.Store)(nil)
	_ ladoupstream.Notices                = (*sqlite.Store)(nil)
	_ ladoupstream.Tasks                  = (*ladotask.Service)(nil)
	_ ports.LadoMergeMethodAdvisor        = (*ladoverify.Service)(nil)
	_ ladoverify.Store                    = (*sqlite.Store)(nil)
)

// wireLadoUpstreamSync builds the upstream sync over LADO's store and task
// service, writing its issues and notices in the developer's response
// language (#116). The daemon starts its loop with Start once workers may
// spawn and calls Wait after the loop's context ended and before the store
// closes. Until a project saves an upstream with the periodic check on, the
// loop reads no repository.
func wireLadoUpstreamSync(cfg config.Config, store *sqlite.Store, tasks *ladotask.Service, log *slog.Logger) *ladoupstream.Service {
	return ladoupstream.New(ladoupstream.Deps{
		Store:    store,
		Tasks:    tasks,
		Notices:  store,
		Language: ladoResponseLanguage(cfg, log),
		Log:      log,
	})
}
