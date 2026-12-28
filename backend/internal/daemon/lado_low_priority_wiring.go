package daemon

// LADO fork (issue #248): LADO's workers start at a lower CPU priority. The
// daemon removes the mark from its own environment, which every session's
// environment is merged over (processenv.Merge), and gives the session
// manager and the AO reviewer the setting. Each wire fails quietly when it
// is missing, the workers then run at the normal priority, so
// lado_low_priority_wiring_test.go checks them.

import (
	"context"
	"log/slog"
	"os"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	reviewcore "github.com/aoagents/agent-orchestrator/backend/internal/review"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

// ladoLowPrioritySessions is the session manager's side of the setting.
type ladoLowPrioritySessions interface {
	SetLadoLowPriority(sessionmanager.LadoLowPrioritySource)
}

// ladoLowPriorityStore reads the setting and a reviewer's worker.
type ladoLowPriorityStore interface {
	LadoDispatchSettings(ctx context.Context) (domain.LadoDispatchSettings, error)
	GetSession(ctx context.Context, id domain.SessionID) (domain.SessionRecord, bool, error)
}

// A signature that drifts fails the build rather than leaving every worker
// at the normal priority at run time.
var (
	_ ladoLowPrioritySessions = (*sessionmanager.Manager)(nil)
	_ ladoLowPriorityStore    = (*sqlite.Store)(nil)
)

// wireLadoLowPriority removes the mark from the daemon's own environment and
// gives the session manager and the AO reviewer the setting. Call it before
// anything spawns or restores.
func wireLadoLowPriority(sessions any, store ladoLowPriorityStore, log *slog.Logger) {
	wireLadoLowPriorityTo(sessions, store, reviewcore.SetLadoReviewerLowPriority, log)
}

// wireLadoLowPriorityTo is wireLadoLowPriority with the reviewer's setter
// given, so a test can see what the reviewer gets.
func wireLadoLowPriorityTo(sessions any, store ladoLowPriorityStore, setReviewer func(reviewcore.LadoReviewerLowPriority), log *slog.Logger) {
	if err := os.Unsetenv(domain.LadoLowPriorityEnv); err != nil {
		log.Warn("LADO could not remove the low priority mark from the daemon's environment", "err", err)
	}
	setting := func(ctx context.Context) (bool, error) {
		settings, err := store.LadoDispatchSettings(ctx)
		if err != nil {
			return false, err
		}
		return settings.LowerWorkerPriority, nil
	}
	if manager, ok := sessions.(ladoLowPrioritySessions); ok {
		manager.SetLadoLowPriority(setting)
	} else {
		log.Error("LADO cannot lower its workers' CPU priority: the session manager takes no priority setting")
	}
	setReviewer(func(ctx context.Context, worker domain.SessionID) (bool, error) {
		rec, ok, err := store.GetSession(ctx, worker)
		if err != nil || !ok || !domain.IsLadoWorkerClientRequestID(rec.ClientRequestID) {
			return false, err
		}
		return setting(ctx)
	})
}
