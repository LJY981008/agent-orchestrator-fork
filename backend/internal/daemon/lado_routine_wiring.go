package daemon

// LADO fork: the routine list of LADO execution workers in the daemon (issue
// #196). The Chat drivers decide a worker's routine commands themselves
// (backend/internal/ladoroutine); the daemon gives them where to record an
// automatic approval and which port is its own, gives the session manager
// the settings a worker launches with, and deletes old records. Each of
// these fails quietly when it is missing, the worker then asks or nothing is
// recorded, so lado_routine_wiring_test.go checks them.

import (
	"context"
	"log/slog"
	"net"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ladoroutine"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

// ladoRoutinePruneInterval is how often old auto-approval records go.
const ladoRoutinePruneInterval = 24 * time.Hour

// ladoRoutineSessions is the session manager's side of the routine list.
type ladoRoutineSessions interface {
	SetLadoRoutineSettings(sessionmanager.LadoRoutineSettingsSource)
}

// ladoRoutineSettingsReader reads a project's routine settings.
type ladoRoutineSettingsReader interface {
	GetLadoRoutineSettings(ctx context.Context, project domain.ProjectID) (domain.LadoRoutineSettings, error)
}

// ladoRoutinePruner deletes the auto-approval records past their retention.
type ladoRoutinePruner interface {
	PruneLadoAutoApprovals(ctx context.Context, now time.Time) (int64, error)
}

// A signature that drifts fails the build rather than leaving a worker
// without its settings or records at run time.
var (
	_ ladoRoutineSessions       = (*sessionmanager.Manager)(nil)
	_ ladoroutine.Sink          = (*sqlite.Store)(nil)
	_ ladoRoutineSettingsReader = (*sqlite.Store)(nil)
	_ ladoRoutinePruner         = (*sqlite.Store)(nil)
)

// wireLadoRoutine gives the routine list where it records automatic
// approvals and the daemon's own port, whose addresses always ask. Both are
// the process's; call it before the Chat drivers are built.
func wireLadoRoutine(sink ladoroutine.Sink, port int) {
	ladoroutine.SetSink(sink)
	ladoroutine.SetDaemonPort(port)
}

// setLadoRoutineBoundPort tells the routine list the port the server bound,
// which is another one when a foreign process holds the configured port.
func setLadoRoutineBoundPort(addr net.Addr) {
	if tcp, ok := addr.(*net.TCPAddr); ok {
		ladoroutine.SetDaemonPort(tcp.Port)
	}
}

// wireLadoRoutineSettings gives the session manager the settings an
// execution worker launches with; call it before anything spawns or
// restores.
func wireLadoRoutineSettings(sessions any, store ladoRoutineSettingsReader, log *slog.Logger) {
	manager, ok := sessions.(ladoRoutineSessions)
	if !ok {
		log.Error("LADO cannot approve workers' routine commands: the session manager takes no routine settings")
		return
	}
	manager.SetLadoRoutineSettings(store.GetLadoRoutineSettings)
}

// startLadoRoutinePrune deletes old auto-approval records now and then every
// interval until ctx ends; the returned channel closes when it stopped. A
// failure is logged and tried again at the next interval.
func startLadoRoutinePrune(ctx context.Context, store ladoRoutinePruner, interval time.Duration, now func() time.Time, log *slog.Logger) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			deleted, err := store.PruneLadoAutoApprovals(ctx, now())
			switch {
			case err != nil && ctx.Err() == nil:
				log.Warn("LADO could not delete old auto-approval records", "err", err)
			case deleted > 0:
				log.Info("LADO deleted old auto-approval records", "count", deleted)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return done
}
