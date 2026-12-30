package daemon

// LADO fork (issue #264): the Gradle registries of ended execution workers.
// The session manager points each execution worker's Gradle daemons at
// <data>/lado/gradle/<session> (session_manager/lado_gradle_daemon.go). The
// watch deletes the folder of an ended worker, and of a session with no
// record, when it starts and on every pass, on every OS: a Gradle daemon
// whose registry is gone stops itself, and Linux's reaper ends it anyway.
// A folder is deleted only under the session's guard, so a restore never
// loses the registry of the session it brings back.

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ladoheavy"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
)

// ladoGradleSessions is the session manager's guard the sweep deletes under.
type ladoGradleSessions interface {
	WithEndedLadoRunSession(ctx context.Context, id domain.SessionID, fn func(context.Context) error) (sessionmanager.LadoReapGuard, error)
}

var _ ladoGradleSessions = (*sessionmanager.Manager)(nil)

// ladoGradleSweep deletes the registries of ended workers. A nil sweep, or
// one without the session manager, deletes nothing.
type ladoGradleSweep struct {
	dataDir  string
	sessions ladoGradleSessions
	store    ladoSessionReader
	log      *slog.Logger
}

// newLadoGradleSweep builds the sweep over sessions, the session manager. It
// logs a warning when sessions is set but has no guard.
func newLadoGradleSweep(cfg config.Config, sessions any, store ladoSessionReader, log *slog.Logger) *ladoGradleSweep {
	sweep := &ladoGradleSweep{dataDir: cfg.DataDir, store: store, log: log}
	if guarded, ok := sessions.(ladoGradleSessions); ok && sessions != nil {
		sweep.sessions = guarded
	} else if sessions != nil {
		log.Warn("LADO cannot delete ended workers' Gradle registries: the session manager has no guard for them")
	}
	return sweep
}

// sweep deletes the folder of each ended execution worker, and of each
// session with no record. A live or busy session's folder, a folder whose
// record cannot be read, a name that is no session's and a symbolic link
// stay.
func (s *ladoGradleSweep) sweep(ctx context.Context) {
	if s == nil || s.sessions == nil || s.store == nil || s.dataDir == "" {
		return
	}
	root := ladoheavy.GradleDir(s.dataDir)
	if info, err := os.Lstat(root); err != nil || !info.IsDir() {
		return
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		s.log.Warn("LADO cannot read the workers' Gradle registries", "dir", root, "err", err)
		return
	}
	for _, entry := range entries {
		if ctx.Err() != nil {
			return
		}
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		session, ok := ladoheavy.GradleSession(entry.Name())
		if !ok {
			continue
		}
		s.sweepOne(ctx, domain.SessionID(session), filepath.Join(root, entry.Name()))
	}
}

func (s *ladoGradleSweep) sweepOne(ctx context.Context, id domain.SessionID, dir string) {
	remove := func(context.Context) error { return os.RemoveAll(dir) }
	res, err := s.sessions.WithEndedLadoRunSession(ctx, id, remove)
	switch {
	case res == sessionmanager.LadoReapRan:
	case res == sessionmanager.LadoReapNotTarget && err == nil:
		_, found, readErr := s.store.GetSession(ctx, id)
		if readErr != nil || found {
			return
		}
		err = remove(ctx)
	default:
		return
	}
	if err != nil && ctx.Err() == nil {
		s.log.Warn("LADO cannot delete an ended worker's Gradle registry", "session", id, "dir", dir, "err", err)
	}
}
