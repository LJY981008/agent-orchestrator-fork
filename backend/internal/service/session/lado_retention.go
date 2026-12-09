package session

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// LADO fork: upstream's session retention (DeleteExpired) deletes archived
// sessions after the set number of days. The lado_ tables name LADO's worker
// sessions by id without a foreign key (TDD §4.2), so a deleted worker leaves
// its execution, part, resolve, plan-worker and relay rows pointing at no
// session: the run panel loses the session, and timings and usage lose its
// history. Retention therefore leaves every session LADO started alone. A
// person can still delete one by hand.

// ladoRetentionKeeps reports whether retention must keep id: a session whose
// client request id marks a worker LADO started. A session that is gone is
// not kept, so the delete reports it as before.
func (s *Service) ladoRetentionKeeps(ctx context.Context, id domain.SessionID) (bool, error) {
	rec, ok, err := s.store.GetSession(ctx, id)
	if err != nil {
		return false, errors.Errorf("read session %s for retention: %w", id, err)
	}
	return ok && domain.IsLadoWorkerClientRequestID(rec.ClientRequestID), nil
}
