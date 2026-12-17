package daemon

import (
	"bytes"
	"context"
	"log"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoselfwatch"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// syncBuffer is a bytes.Buffer safe for the handler's concurrent writes.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// ladoSelfWatchWiringStore opens a store with one LADO project, "mer",
// whose self-watch is saved with enabled.
func ladoSelfWatchWiringStore(t *testing.T, ctx context.Context, enabled bool) *sqlite.Store {
	t.Helper()
	store := sqlitetest.MustOpen(t)
	at := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: "mer", Path: t.TempDir(), RegisteredAt: at}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	if _, err := store.SetLadoMode(ctx, "mer", true, at); err != nil {
		t.Fatalf("SetLadoMode: %v", err)
	}
	settings := domain.DefaultLadoSelfWatchSettings("mer")
	settings.Enabled = enabled
	settings.ErrorMinCount = 3
	settings.WarnMinCount = 2
	if err := store.PutLadoSelfWatchSettings(ctx, settings); err != nil {
		t.Fatalf("PutLadoSelfWatchSettings: %v", err)
	}
	return store
}

// ladoSelfWatchWired installs the Tap the way Run does: the default logger
// over the daemon's handler, then the daemon's logger wrapped. It returns
// the daemon's wrapped logger, the Tap, the self-watch and the restore
// func.
func ladoSelfWatchWired(t *testing.T, ctx context.Context, store *sqlite.Store, out *syncBuffer) (*slog.Logger, *ladoselfwatch.Tap, *ladoSelfWatch, func()) {
	t.Helper()
	useLadoStoredTokens(t, nil)
	cfg := config.Config{DataDir: t.TempDir(), StateDir: t.TempDir()}
	daemonLog := slog.New(slog.NewTextHandler(out, &slog.HandlerOptions{Level: slog.LevelDebug}))
	tap := ladoselfwatch.NewTap()
	restore := installLadoSelfWatchDefault(tap, daemonLog)
	daemonLog = slog.New(tap.Handler(daemonLog.Handler()))
	work := wireLadoWork(ctx, cfg, store, &recordingProjectCloner{}, ladoWorkDeps{}, daemonLog)
	return daemonLog, tap, wireLadoSelfWatch(cfg, store, work.tasks, tap, daemonLog), restore
}

func ladoSelfIncidentsByKind(t *testing.T, store *sqlite.Store) map[string]domain.LadoSelfIncident {
	t.Helper()
	incidents, err := store.ListLadoSelfIncidents(context.Background(), "mer", 50)
	if err != nil {
		t.Fatalf("ListLadoSelfIncidents: %v", err)
	}
	byKind := map[string]domain.LadoSelfIncident{}
	for _, inc := range incidents {
		byKind[inc.Kind] = inc
	}
	return byKind
}

// TestWireLadoSelfWatchCountsTheDaemonAndDefaultLoggers: with self-watch
// on, the same error from the daemon's logger three times becomes one queued
// incident of count 3 and a warning of the default logger an incident too;
// the log package writes without looping; once stopped, the default logger
// and the log package's writer are what they were.
func TestWireLadoSelfWatchCountsTheDaemonAndDefaultLoggers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := ladoSelfWatchWiringStore(t, ctx, true)
	prevDefault := slog.Default()
	prevWriter := log.Writer()
	out := &syncBuffer{}
	daemonLog, tap, watch, restore := ladoSelfWatchWired(t, ctx, store, out)
	defer restore()
	watch.Start(ctx)

	deadline := time.Now().Add(10 * time.Second)
	for !tap.On() {
		if time.Now().After(deadline) {
			t.Fatal("the Tap did not turn on")
		}
		time.Sleep(10 * time.Millisecond)
	}

	for range 3 {
		daemonLog.Error("self watch wiring broke", "err", "boom")
	}
	for range 2 {
		slog.Default().Warn("self watch default warned")
	}
	printed := make(chan struct{})
	go func() {
		log.Print("self watch log package line")
		close(printed)
	}()
	select {
	case <-printed:
	case <-time.After(5 * time.Second):
		t.Fatal("log.Print did not return")
	}

	cancel()
	watch.Wait()

	byKind := ladoSelfIncidentsByKind(t, store)
	var errInc, warnInc *domain.LadoSelfIncident
	for kind, inc := range byKind {
		switch {
		case strings.Contains(kind, "self watch wiring broke"):
			errInc = &inc
		case strings.Contains(kind, "self watch default warned"):
			warnInc = &inc
		}
	}
	if errInc == nil {
		t.Fatalf("no incident for the daemon logger's error; incidents %v", byKind)
	}
	if errInc.Count != 3 || errInc.State != domain.LadoSelfIncidentQueued || errInc.Level != domain.LadoSelfLevelError {
		t.Fatalf("error incident = count %d state %s level %s, want 3 queued error", errInc.Count, errInc.State, errInc.Level)
	}
	if warnInc == nil {
		t.Fatalf("no incident for the default logger's warning; incidents %v", byKind)
	}
	if warnInc.Count != 2 || warnInc.Level != domain.LadoSelfLevelWarn {
		t.Fatalf("warn incident = count %d level %s, want 2 warn", warnInc.Count, warnInc.Level)
	}
	for _, line := range []string{"self watch wiring broke", "self watch default warned", "self watch log package line"} {
		if !strings.Contains(out.String(), line) {
			t.Fatalf("the daemon's handler did not write %q:\n%s", line, out.String())
		}
	}

	restore()
	if slog.Default() != prevDefault {
		t.Fatal("slog.Default was not restored")
	}
	if log.Writer() != prevWriter {
		t.Fatal("log.Writer was not restored")
	}
}

// TestWireLadoSelfWatchOffWritesNoIncident: with self-watch off, an error
// of the daemon's logger leaves lado_self_incidents empty.
func TestWireLadoSelfWatchOffWritesNoIncident(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := ladoSelfWatchWiringStore(t, ctx, false)
	daemonLog, _, watch, restore := ladoSelfWatchWired(t, ctx, store, &syncBuffer{})
	defer restore()
	watch.Start(ctx)

	for range 5 {
		daemonLog.Error("self watch off broke", "err", "boom")
		slog.Default().Error("self watch off default broke")
	}
	time.Sleep(100 * time.Millisecond)
	cancel()
	watch.Wait()

	if byKind := ladoSelfIncidentsByKind(t, store); len(byKind) != 0 {
		t.Fatalf("incidents with self-watch off: %v", byKind)
	}
}
