package daemon

// LADO fork: wiring of the workspace asset folder list the settings card
// reads (issues #22, #137).

import (
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoworkspaceassets"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var (
	_ controllers.LadoWorkspaceAssetsService = (*ladoworkspaceassets.Service)(nil)
	_ ladoworkspaceassets.Projects           = (*sqlite.Store)(nil)
	_ ladoworkspaceassets.Repos              = (*sqlite.Store)(nil)
)

// wireLadoWorkspaceAssets builds the asset folder list from AO's project
// registry and workspace repo rows, the same inputs session start reads.
func wireLadoWorkspaceAssets(store *sqlite.Store) *ladoworkspaceassets.Service {
	return ladoworkspaceassets.New(ladoworkspaceassets.Deps{Projects: store, Repos: store})
}
