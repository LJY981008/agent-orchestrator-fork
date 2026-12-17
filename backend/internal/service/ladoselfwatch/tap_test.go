package ladoselfwatch

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// tapTestLogger is a logger whose records go through an on Tap into a text
// handler at level.
func tapTestLogger(level slog.Level) (*Tap, *slog.Logger, *bytes.Buffer) {
	tap := NewTap()
	tap.SetEnabled(true)
	var out bytes.Buffer
	inner := slog.NewTextHandler(&out, &slog.HandlerOptions{Level: level})
	return tap, slog.New(tap.Handler(inner)), &out
}

// tapTake reads the events waiting in the Tap's queue.
func tapTake(tap *Tap) []domain.LadoSelfEvent {
	var out []domain.LadoSelfEvent
	for {
		select {
		case ev := <-tap.Events():
			out = append(out, ev)
		default:
			return out
		}
	}
}

func TestTapSkipsSelfMarkedLoggers(t *testing.T) {
	tap, log, _ := tapTestLogger(slog.LevelInfo)
	log.With(SelfLogAttr).Error("collector failed")
	log.With(slog.Bool(domain.LadoSelfWatchLogKey, true)).Warn("analysis loop warned")
	log.With(SelfLogAttr).With("k", "v").WithGroup("g").Error("derived from a self logger")
	log.Error("record marked itself", SelfLogAttr)
	log.Error("record marked itself in a group", slog.Group("g", SelfLogAttr))
	if got := tapTake(tap); len(got) != 0 {
		t.Fatalf("self-marked records queued: %+v", got)
	}
	// A false mark is not the self mark.
	log.With(slog.Bool(domain.LadoSelfWatchLogKey, false)).Error("not self")
	if got := tapTake(tap); len(got) != 1 {
		t.Fatalf("events = %d, want 1", len(got))
	}
}

func TestTapQueuesErrorsWithAttributes(t *testing.T) {
	tap, log, out := tapTestLogger(slog.LevelInfo)
	log.With("k", "v").Error("store write failed", "session", "s-1", "task", "t-1", "project", "p-1")
	got := tapTake(tap)
	if len(got) != 1 {
		t.Fatalf("events = %d, want 1", len(got))
	}
	ev := got[0]
	if ev.Source != domain.LadoSelfSourceDaemonLog || ev.Level != domain.LadoSelfLevelError || ev.Kind != "store write failed" {
		t.Fatalf("event = %+v", ev)
	}
	if !strings.Contains(ev.Detail, `k="v"`) || !strings.Contains(ev.Detail, "store write failed") || !strings.Contains(ev.Detail, "tap_test.go:") {
		t.Fatalf("detail = %q, want the attribute, the message and the file", ev.Detail)
	}
	if ev.SessionID != "s-1" || ev.TaskID != "t-1" || ev.ProjectID != "p-1" {
		t.Fatalf("ids = %q %q %q", ev.SessionID, ev.TaskID, ev.ProjectID)
	}
	if !strings.Contains(ev.Location, "TestTapQueuesErrorsWithAttributes") {
		t.Fatalf("location = %q, want the calling function", ev.Location)
	}
	if ev.At.IsZero() || ev.Key != "" {
		t.Fatalf("at = %v key = %q", ev.At, ev.Key)
	}
	if !strings.Contains(out.String(), "store write failed") {
		t.Fatalf("inner handler did not get the record: %q", out.String())
	}

	log.Warn("slow projection")
	got = tapTake(tap)
	if len(got) != 1 || got[0].Level != domain.LadoSelfLevelWarn {
		t.Fatalf("warn events = %+v", got)
	}
	log.Info("routine")
	log.Debug("noise")
	if got := tapTake(tap); len(got) != 0 {
		t.Fatalf("info and debug queued: %+v", got)
	}
}

func TestTapKeepsWorkingAfterWithGroup(t *testing.T) {
	tap, log, _ := tapTestLogger(slog.LevelInfo)
	log.WithGroup("lado").With("part", "collect").Error("grouped failure", "n", 3)
	got := tapTake(tap)
	if len(got) != 1 {
		t.Fatalf("events = %d, want 1", len(got))
	}
	if !strings.Contains(got[0].Detail, `lado.part="collect"`) || !strings.Contains(got[0].Detail, `lado.n="3"`) {
		t.Fatalf("detail = %q, want grouped attributes", got[0].Detail)
	}
}

func TestTapKeepsTheInnerLevel(t *testing.T) {
	tap, log, out := tapTestLogger(slog.LevelError)
	if !log.Enabled(context.Background(), slog.LevelInfo) {
		t.Fatal("an on Tap must see INFO records for 'http request'")
	}
	log.Warn("only for the tap")
	if got := tapTake(tap); len(got) != 1 {
		t.Fatalf("events = %d, want 1", len(got))
	}
	if out.Len() != 0 {
		t.Fatalf("inner handler got a record below its level: %q", out.String())
	}
	log.Info("below both")
	if out.Len() != 0 || len(tapTake(tap)) != 0 {
		t.Fatal("an INFO record other than 'http request' went somewhere")
	}

	tap.SetEnabled(false)
	if log.Enabled(context.Background(), slog.LevelWarn) {
		t.Fatal("an off Tap must not widen the inner level")
	}
	if log.With(SelfLogAttr).Enabled(context.Background(), slog.LevelWarn) {
		t.Fatal("a self logger must not widen the inner level")
	}
}

func TestTapQueuesHTTP5xx(t *testing.T) {
	tap, log, _ := tapTestLogger(slog.LevelInfo)
	log.Info("http request", "id", "r1", "method", "GET", "path", "/api/lado/projects", "status", 503, "duration", time.Millisecond)
	log.Info("http request", "id", "r2", "method", "GET", "path", "/api/lado/projects", "status", 200)
	log.Info("http request", "id", "r3", "method", "POST", "path", "/api/x", "status", 404)
	got := tapTake(tap)
	if len(got) != 1 {
		t.Fatalf("events = %+v, want the 503 only", got)
	}
	ev := got[0]
	if ev.Level != domain.LadoSelfLevelError || ev.Kind != "http 5xx GET /api/lado/projects" || ev.Location != "httpd" {
		t.Fatalf("event = %+v", ev)
	}
}

func TestTapOffQueuesNothing(t *testing.T) {
	tap, log, out := tapTestLogger(slog.LevelInfo)
	tap.SetEnabled(false)
	log.Error("failure while off")
	log.Info("http request", "status", 500, "method", "GET", "path", "/")
	if got := tapTake(tap); len(got) != 0 {
		t.Fatalf("off Tap queued %+v", got)
	}
	if !strings.Contains(out.String(), "failure while off") {
		t.Fatal("an off Tap must still pass records to the inner handler")
	}
}

func TestTapFullQueueDoesNotBlock(t *testing.T) {
	tap := NewTap()
	tap.SetEnabled(true)
	log := slog.New(tap.Handler(slog.NewTextHandler(io.Discard, nil)))
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range tapQueueSize + 10 {
			log.Error("flood")
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Handle blocked on a full queue")
	}
	if n := tap.TakeDropped(); n != 10 {
		t.Fatalf("dropped = %d, want 10", n)
	}
	if n := tap.TakeDropped(); n != 0 {
		t.Fatalf("dropped after take = %d, want 0", n)
	}
	if got := len(tapTake(tap)); got != tapQueueSize {
		t.Fatalf("queued = %d, want %d", got, tapQueueSize)
	}
}

func TestTapClipKeepsRunes(t *testing.T) {
	s := strings.Repeat("가", 10) // 3 bytes each
	if got := tapClip(s, 7); got != "가가" {
		t.Fatalf("clip = %q", got)
	}
	if got := tapClip("short", 10); got != "short" {
		t.Fatalf("clip = %q", got)
	}
}
