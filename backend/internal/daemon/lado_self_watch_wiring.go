package daemon

// LADO fork: wiring of self-watch (issue #170, docs/LJY-PRD/TDD.md "자가
// 개선"). The daemon's logger and the default logger pass a Tap, which
// queues their warnings and errors while self-watch is on; the collector
// turns them and the probed sources into incidents, LADO's task service runs
// one read-only analysis session at a time, and the service files the
// analysed incidents as issues, tasks and plan requests.

import (
	"context"
	"log"
	"log/slog"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladogate"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoselfwatch"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var (
	_ controllers.LadoSelfWatchService = (*ladoselfwatch.Service)(nil)
	_ ladotask.SelfAnalyses            = (*ladoselfwatch.Service)(nil)
	_ ladogate.SelfAnalysts            = (*ladoselfwatch.Service)(nil)
	_ ladoselfwatch.CollectStore       = (*sqlite.Store)(nil)
	_ ladoselfwatch.CollectNotices     = (*sqlite.Store)(nil)
	_ ladoselfwatch.FileStore          = (*sqlite.Store)(nil)
	_ ladoselfwatch.FileNotices        = (*sqlite.Store)(nil)
	_ ladoselfwatch.FileProjects       = (*sqlite.Store)(nil)
	_ ladoselfwatch.SelfTasks          = (*ladotask.Service)(nil)
	_ ladoselfwatch.Plans              = (*ladotask.Service)(nil)
	_ ladoselfwatch.Repos              = (*ladotask.Service)(nil)
	_ ladoselfwatch.Kicker             = (*ladoselfwatch.Collector)(nil)
)

// ladoSelfWatch is self-watch's two halves: the collector and the service.
type ladoSelfWatch struct {
	collector *ladoselfwatch.Collector
	service   *ladoselfwatch.Service
	done      []<-chan struct{}
}

// wireLadoSelfWatch builds self-watch over the store and LADO's task
// service, reading the daemon logger's Tap. Its loggers carry
// ladoselfwatch.SelfLogAttr, so self-watch's own warnings make no
// incidents. The daemon installs the service in the task service and the
// worker gate, then starts it once workers may spawn.
func wireLadoSelfWatch(cfg config.Config, store *sqlite.Store, tasks *ladotask.Service, tap *ladoselfwatch.Tap, logger *slog.Logger) *ladoSelfWatch {
	logger = logger.With(ladoselfwatch.SelfLogAttr)
	language := ladoResponseLanguage(cfg, logger)
	collector := ladoselfwatch.NewCollector(ladoselfwatch.CollectDeps{
		Store:    store,
		Notices:  store,
		Language: language,
		Tap:      tap,
		Log:      logger,
	})
	service := ladoselfwatch.New(ladoselfwatch.Deps{
		Store:     store,
		Tasks:     tasks,
		Plans:     tasks,
		Notices:   store,
		Projects:  store,
		Repos:     tasks,
		Language:  language,
		Collector: collector,
		Log:       logger,
	})
	return &ladoSelfWatch{collector: collector, service: service}
}

// Start runs the collector and the service until ctx ends.
func (w *ladoSelfWatch) Start(ctx context.Context) {
	w.done = append(w.done, w.collector.Start(ctx), w.service.Start(ctx))
}

// Wait returns once both loops have stopped; the collector writes what it
// gathered before it does.
func (w *ladoSelfWatch) Wait() {
	for _, done := range w.done {
		<-done
	}
}

// installLadoSelfWatchDefault makes the default slog logger, and through it
// the log package, write to the daemon's handler through the Tap, at the
// default logger's info floor: lifecycle and other packages write their
// warnings there rather than to the daemon's logger. Wrapping Go's default
// handler instead would loop, because SetDefault sends the log package's
// output to the new handler and the default handler writes through it. The
// returned func puts back the default logger and the log package's writer
// and flags; the daemon's tests run Run more than once in one process.
// daemonLog is the daemon's logger before the Tap wraps it, so a record of
// either logger passes the Tap once.
func installLadoSelfWatchDefault(tap *ladoselfwatch.Tap, daemonLog *slog.Logger) func() {
	prevDefault := slog.Default()
	prevWriter := log.Writer()
	prevFlags := log.Flags()
	slog.SetDefault(slog.New(tap.Handler(ladoInfoFloor{inner: daemonLog.Handler()})))
	return func() {
		slog.SetDefault(prevDefault)
		log.SetOutput(prevWriter)
		log.SetFlags(prevFlags)
	}
}

// ladoInfoFloor passes only records at info or above, the default logger's
// level, so the daemon's debug level does not reach the default logger.
type ladoInfoFloor struct {
	inner slog.Handler
}

func (h ladoInfoFloor) Enabled(ctx context.Context, level slog.Level) bool {
	return level >= slog.LevelInfo && h.inner.Enabled(ctx, level)
}

func (h ladoInfoFloor) Handle(ctx context.Context, r slog.Record) error {
	return h.inner.Handle(ctx, r)
}

func (h ladoInfoFloor) WithAttrs(attrs []slog.Attr) slog.Handler {
	return ladoInfoFloor{inner: h.inner.WithAttrs(attrs)}
}

func (h ladoInfoFloor) WithGroup(name string) slog.Handler {
	return ladoInfoFloor{inner: h.inner.WithGroup(name)}
}
