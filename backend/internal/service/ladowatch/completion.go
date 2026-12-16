package ladowatch

// LADO fork: a worker that reported done is not nudged, for it waits for
// LADO or the owner. Under enforce completion checks (#122) a done whose
// newest enforce check found conditions missing is sent back to the worker
// with what is missing: the worker works again, and the stall watch wakes it
// as any worker that went quiet. An escalated check waits for a human, so it
// keeps the done answering.

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// CompletionStore reads the completion checks of a worker. *store.Store
// implements it; a Store without it keeps every done answering.
type CompletionStore interface {
	LadoCompletionSettings(ctx context.Context) (domain.LadoCompletionSettings, error)
	LadoCompletionChecksBySession(ctx context.Context, sessionID domain.SessionID) ([]domain.LadoCompletionCheck, error)
	LatestLadoDoneReport(ctx context.Context, sessionID domain.SessionID) (domain.LadoCompletionDone, bool, error)
}

// completionReopened reports whether the worker's newest done was sent back:
// the newest enforce check of that done is incomplete and the execution is
// still enforced (a part only while parts are judged). A read that failed
// keeps the done answering.
func (s *Service) completionReopened(ctx context.Context, exec domain.LadoExecution) bool {
	cs, ok := s.deps.Store.(CompletionStore)
	if !ok {
		return false
	}
	done, found, err := cs.LatestLadoDoneReport(ctx, exec.SessionID)
	if err != nil || !found {
		return false
	}
	checks, err := cs.LadoCompletionChecksBySession(ctx, exec.SessionID)
	if err != nil {
		return false
	}
	var newest domain.LadoCompletionCheck
	for _, c := range checks {
		if c.ReportID == done.ReportID && c.Mode == domain.LadoCompletionEnforce && (newest.ID == "" || !c.CreatedAt.Before(newest.CreatedAt)) {
			newest = c
		}
	}
	if newest.ID == "" || newest.State != domain.LadoCompletionIncomplete {
		return false
	}
	settings, err := cs.LadoCompletionSettings(ctx)
	if err != nil {
		return false
	}
	// An enforce check is never a multi-repository run's, and a part is
	// enforced only while parts are judged (domain.LadoCompletionEnforced).
	return domain.LadoCompletionEnforced(settings, exec, false)
}
