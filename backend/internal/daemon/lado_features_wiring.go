package daemon

// LADO fork: wiring of the feature status (issue #278). The service reads the
// store, the knowledge garden's settings and the Ask list; it writes nothing.

import (
	"context"
	"log/slog"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoask"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladofeatures"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoknowledge"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var (
	_ ladofeatures.Store              = (*sqlite.Store)(nil)
	_ ladofeatures.Garden             = (*ladoknowledge.Service)(nil)
	_ controllers.LadoFeaturesService = (*ladofeatures.Service)(nil)
)

// wireLadoFeatures builds the feature status. A nil knowledge or asks makes
// only that feature unknown.
func wireLadoFeatures(store *sqlite.Store, knowledge *ladoknowledge.Service, asks *ladoask.Service, log *slog.Logger) *ladofeatures.Service {
	deps := ladofeatures.Deps{Store: store, Log: log}
	if knowledge != nil {
		deps.Garden = knowledge
	}
	if asks != nil {
		deps.Asks = ladoFeatureAsks{asks: asks}
	}
	return ladofeatures.New(deps)
}

// ladoFeatureAsks counts the Ask list's questions that wait for the
// developer's answer, blocking or not.
type ladoFeatureAsks struct {
	asks *ladoask.Service
}

func (a ladoFeatureAsks) OpenAsks(ctx context.Context, projectID domain.ProjectID) (int, error) {
	v, err := a.asks.List(ctx, projectID)
	if err != nil {
		return 0, err
	}
	return len(v.Open) + len(v.Gone) + len(v.NonBlocking), nil
}
