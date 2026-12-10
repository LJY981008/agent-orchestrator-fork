package chat

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// ladoDeferredLog counts "side provider cleanup deferred" warnings and keeps
// the fork attribute of each.
type ladoDeferredLog struct {
	mu    sync.Mutex
	forks []string
}

func (h *ladoDeferredLog) Enabled(context.Context, slog.Level) bool { return true }
func (h *ladoDeferredLog) WithAttrs([]slog.Attr) slog.Handler       { return h }
func (h *ladoDeferredLog) WithGroup(string) slog.Handler            { return h }
func (h *ladoDeferredLog) Handle(_ context.Context, r slog.Record) error {
	if r.Level != slog.LevelWarn || r.Message != "side provider cleanup deferred" {
		return nil
	}
	fork := ""
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "fork" {
			fork = a.Value.String()
		}
		return true
	})
	h.mu.Lock()
	h.forks = append(h.forks, fork)
	h.mu.Unlock()
	return nil
}

func (h *ladoDeferredLog) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.forks)
}

type ladoCleanupClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *ladoCleanupClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *ladoCleanupClock) set(t time.Time) {
	c.mu.Lock()
	c.now = t
	c.mu.Unlock()
}

func TestLadoSideCleanupBacksOffFailingFork(t *testing.T) {
	start := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	clock := &ladoCleanupClock{now: start}
	log := &ladoDeferredLog{}
	svc := New(Options{AppRunID: "run", Now: clock.Now, Log: slog.New(log)})
	var attempts []time.Duration
	conv := &sideCleanupTestConversation{deleteErr: errors.New("provider host unavailable")}
	conv.onDelete = func() { attempts = append(attempts, clock.Now().Sub(start)) }
	svc.controllers["session"] = &Controller{conv: conv}
	store := svc.sides.store.(*memorySideStore)
	store.cleanup["fork"] = domain.SideProviderCleanup{ForkID: "fork", SessionID: "session"}

	// The cleanup loop ticks every 30 seconds; run an hour of ticks.
	for tick := range 120 {
		clock.set(start.Add(time.Duration(tick) * 30 * time.Second))
		svc.sides.retryCleanup()
	}

	want := []time.Duration{0, 30 * time.Second, 60 * time.Second, 120 * time.Second, 240 * time.Second,
		480 * time.Second, 960 * time.Second, 1920 * time.Second}
	if len(attempts) > 8 || !slices.Equal(attempts, want) {
		t.Fatalf("deletion attempts at %v, want %v", attempts, want)
	}
	if got := log.count(); got > 8 || got != len(attempts) {
		t.Fatalf("deferred warnings = %d, attempts = %d", got, len(attempts))
	}
	if log.forks[0] != "fork" {
		t.Fatalf("warning did not name the fork: %q", log.forks[0])
	}
	if _, ok := store.cleanup["fork"]; !ok {
		t.Fatal("an unknown failure dropped the cleanup record")
	}
}

func TestLadoSideCleanupClearsAfterSuccess(t *testing.T) {
	start := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	clock := &ladoCleanupClock{now: start}
	dir := t.TempDir()
	svc := New(Options{DataDir: dir, AppRunID: "run", Now: clock.Now})
	conv := &sideCleanupTestConversation{deleteErr: errors.New("provider host unavailable")}
	svc.controllers["session"] = &Controller{conv: conv, harness: domain.HarnessClaudeCode}
	_, _ = svc.sides.store.ClaimSideLaunch(t.Context(), "run", start)
	// A fork recorded by an earlier app run is queued for cleanup at once.
	side := domain.SideConversation{ID: "side", SessionID: "session", AppRunID: "earlier-run", Harness: domain.HarnessClaudeCode}
	if err := svc.sides.writeForkRecord(t.Context(), side, "fork", false); err != nil {
		t.Fatal(err)
	}
	store := svc.sides.store.(*memorySideStore)
	if _, ok := store.cleanup["fork"]; !ok {
		t.Fatalf("fork was not queued for cleanup: %v", store.cleanup)
	}

	for tick := range 10 {
		clock.set(start.Add(time.Duration(tick) * 30 * time.Second))
		svc.sides.retryCleanup()
	}
	failures := len(conv.deleted)
	if failures < 3 {
		t.Fatalf("expected several failed attempts, got %d", failures)
	}
	if svc.sides.ladoCleanup.due("fork", clock.Now()) {
		t.Fatal("expected the failing fork to be waiting out its backoff")
	}

	conv.deleteErr = nil
	clock.set(clock.Now().Add(ladoForkCleanupMaxDelay))
	svc.sides.retryCleanup()
	if len(conv.deleted) != failures+1 {
		t.Fatalf("successful attempt did not run: %v", conv.deleted)
	}
	if len(store.cleanup) != 0 {
		t.Fatalf("cleanup record left after success: %v", store.cleanup)
	}
	files, err := filepath.Glob(filepath.Join(dir, "side-forks", "*.json"))
	if err != nil || len(files) != 0 {
		t.Fatalf("fork journal left after success: %v %v", files, err)
	}
	svc.sides.ladoCleanup.mu.Lock()
	_, kept := svc.sides.ladoCleanup.entries["fork"]
	svc.sides.ladoCleanup.mu.Unlock()
	if kept {
		t.Fatal("backoff entry left after success")
	}
}

func TestLadoSideCleanupIsolatesForks(t *testing.T) {
	start := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	clock := &ladoCleanupClock{now: start}
	svc := New(Options{AppRunID: "run", Now: clock.Now})
	failing := &sideCleanupTestConversation{deleteErr: errors.New("provider host unavailable")}
	healthy := &sideCleanupTestConversation{}
	svc.controllers["failing"] = &Controller{conv: failing}
	svc.controllers["healthy"] = &Controller{conv: healthy}
	store := svc.sides.store.(*memorySideStore)
	store.cleanup["stuck"] = domain.SideProviderCleanup{ForkID: "stuck", SessionID: "failing"}

	// Drive the failing fork deep into its backoff.
	for tick := range 6 {
		clock.set(start.Add(time.Duration(tick) * 30 * time.Second))
		svc.sides.retryCleanup()
	}
	if svc.sides.ladoCleanup.due("stuck", clock.Now()) {
		t.Fatal("expected the failing fork to be backing off")
	}
	stuckAttempts := len(failing.deleted)

	// A new fork queued meanwhile is tried on the very next tick.
	store.cleanup["fresh"] = domain.SideProviderCleanup{ForkID: "fresh", SessionID: "healthy"}
	clock.set(clock.Now().Add(30 * time.Second))
	svc.sides.retryCleanup()
	if !slices.Equal(healthy.deleted, []string{"fresh"}) {
		t.Fatalf("another fork's backoff blocked a first attempt: %v", healthy.deleted)
	}
	if _, ok := store.cleanup["fresh"]; ok {
		t.Fatal("successful fork stayed queued")
	}
	if len(failing.deleted) != stuckAttempts {
		t.Fatalf("failing fork retried during its backoff: %v", failing.deleted)
	}
	if _, ok := store.cleanup["stuck"]; !ok {
		t.Fatal("failing fork lost its cleanup record")
	}
}
