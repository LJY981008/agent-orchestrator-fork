package daemon

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

// LADO fork (issue #224): the periodic loops (native session, reaper,
// activity and artifact observers, auto-review, LADO notices) only act on
// live sessions, but reading every session row each tick cost the daemon
// most of its CPU once thousands of terminated sessions piled up.
// ladoLiveSessionStore narrows both session list reads to the live rows and
// leaves every other store method as it is.
//
// The wiring test (lado_live_sessions_test.go) fails when any of the six
// call sites stops receiving this adapter, so an upstream sync cannot turn
// it off without notice.
type ladoLiveSessionStore struct {
	*sqlite.Store
}

func ladoLiveSessions(store *sqlite.Store) ladoLiveSessionStore {
	return ladoLiveSessionStore{Store: store}
}

// ListAllSessions returns the live sessions of every project.
func (s ladoLiveSessionStore) ListAllSessions(ctx context.Context) ([]domain.SessionRecord, error) {
	return s.Store.ListLiveSessions(ctx)
}

// ListSessions returns one project's live sessions. Live rows are few, so it
// filters the live list instead of adding a per-project query.
func (s ladoLiveSessionStore) ListSessions(ctx context.Context, project domain.ProjectID) ([]domain.SessionRecord, error) {
	live, err := s.Store.ListLiveSessions(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.SessionRecord, 0, len(live))
	for _, rec := range live {
		if rec.ProjectID == project {
			out = append(out, rec)
		}
	}
	return out, nil
}
