package ladogate

// LADO fork: part reviewers (issue #106, docs/LJY-PRD/TDD.md §5.4). LADO's
// queue starts a read-only part reviewer session for a part that reported
// done, with the client request id lado:part-review/<review id>. The gate
// grants that spawn only while the review row is starting it; the session
// then runs read-only like a plan worker (domain.IsLadoReadOnlyClientRequestID
// counts it, so ReadOnlySession and execution take it without a case here).

import (
	"context"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// ladoPartReviewerPrefix starts every part reviewer's client request id.
const ladoPartReviewerPrefix = "lado:part-review/"

// partReviewerRequired refuses a spawn under the part reviewer prefix that
// LADO's queue does not start now.
func partReviewerRequired(cfg ports.SpawnConfig) error {
	return apierr.Conflict("LADO_PART_REVIEWER_REQUIRED",
		"Client request ids that start with lado:part-review/ are LADO's: only its queue starts part reviewers with them.",
		map[string]any{"projectId": string(cfg.ProjectID), "clientRequestId": cfg.ClientRequestID})
}

// partReviewerGranted reports whether the spawn is a part reviewer's, and
// whether LADO starts it now: it is a worker, its hash fits its client
// request id (domain.LadoPartReviewerHash), and a starting part review row
// asks for that id right now for a task of the spawn's project. Any other id
// under lado:part-review/ counts as a part reviewer's and is never granted.
func (g *Gate) partReviewerGranted(ctx context.Context, cfg ports.SpawnConfig) (bool, bool, error) {
	if _, ok := domain.ParseLadoPartReviewerClientRequestID(cfg.ClientRequestID); !ok {
		return strings.HasPrefix(cfg.ClientRequestID, ladoPartReviewerPrefix), false, nil
	}
	if g.grants == nil || cfg.Kind != domain.KindWorker || cfg.ProjectID == "" ||
		cfg.ClientRequestHash != domain.LadoPartReviewerHash(cfg.ClientRequestID) {
		return true, false, nil
	}
	grant, err := g.grants.LadoPartReviewSpawnGrant(ctx, cfg.ClientRequestID, time.Now())
	if err != nil {
		return true, false, errors.Errorf("LADO gate: read part review grant %s: %w", cfg.ClientRequestID, err)
	}
	return true, grant.Active && grant.ProjectID == cfg.ProjectID && grant.Hash == cfg.ClientRequestHash, nil
}
