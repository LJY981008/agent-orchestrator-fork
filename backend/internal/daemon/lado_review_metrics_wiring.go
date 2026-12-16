package daemon

// LADO fork: wiring of a project's review and verification metrics (issue
// #126, docs/LJY-PRD/TDD.md §5.13). The metrics read the store and, for what
// came after a merge, the PR's repository through the verification service.

import (
	"log/slog"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladometrics"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoverify"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var (
	_ controllers.LadoReviewMetricsService = (*ladometrics.Service)(nil)
	_ ladometrics.MergedCommits            = (*ladoverify.Service)(nil)
	_ ladometrics.Store                    = (*sqlite.Store)(nil)
)

// wireLadoReviewMetrics builds the metrics service. Without a verification
// service the merged PRs read unknown: Commits stays a nil interface, not a
// typed nil the service would call.
func wireLadoReviewMetrics(store *sqlite.Store, verify *ladoverify.Service, log *slog.Logger) *ladometrics.Service {
	deps := ladometrics.Deps{Store: store, Log: log}
	if verify != nil {
		deps.Commits = verify
	}
	return ladometrics.New(deps)
}
