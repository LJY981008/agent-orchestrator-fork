package daemon

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	reviewcore "github.com/aoagents/agent-orchestrator/backend/internal/review"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
)

// LADO fork (#248): every wire of the worker priority fails quietly when it
// is missing, so each is checked here: the daemon's own environment, the
// session manager's setting, the reviewer's and the call in daemon.go.

type ladoLowPrioritySpy struct {
	source sessionmanager.LadoLowPrioritySource
}

func (s *ladoLowPrioritySpy) SetLadoLowPriority(src sessionmanager.LadoLowPrioritySource) {
	s.source = src
}

func TestWireLadoLowPriorityGivesBothSidesTheSetting(t *testing.T) {
	ctx := context.Background()
	store := ladoRoutineTestStore(t)
	now := time.Now().UTC()
	ids := map[string]domain.SessionID{}
	for name, crid := range map[string]string{"lado": "lado:lado-queue-1/1", "plain": ""} {
		rec, err := store.CreateSession(ctx, domain.SessionRecord{
			ProjectID: ladoRoutineTestProject, Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, Mode: domain.SessionModeChat,
			ClientRequestID: crid, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			t.Fatalf("seed %s: %v", name, err)
		}
		ids[name] = rec.ID
	}
	t.Setenv(domain.LadoLowPriorityEnv, "1")

	spy := &ladoLowPrioritySpy{}
	var reviewer reviewcore.LadoReviewerLowPriority
	wireLadoLowPriorityTo(spy, store, func(src reviewcore.LadoReviewerLowPriority) { reviewer = src }, ladoRoutineTestLog())
	if _, ok := os.LookupEnv(domain.LadoLowPriorityEnv); ok {
		t.Fatalf("the daemon kept %s in its own environment", domain.LadoLowPriorityEnv)
	}
	if spy.source == nil || reviewer == nil {
		t.Fatalf("sources: session manager %v, reviewer %v; want both", spy.source != nil, reviewer != nil)
	}
	want := func(on bool) {
		t.Helper()
		if got, err := spy.source(ctx); err != nil || got != on {
			t.Fatalf("session manager source = %v, %v; want %v", got, err, on)
		}
		if got, err := reviewer(ctx, ids["lado"]); err != nil || got != on {
			t.Fatalf("reviewer of a LADO worker = %v, %v; want %v", got, err, on)
		}
		for _, other := range []domain.SessionID{ids["plain"], "missing"} {
			if got, err := reviewer(ctx, other); err != nil || got {
				t.Fatalf("reviewer of %s = %v, %v; want false", other, got, err)
			}
		}
	}
	want(true) // the default
	settings, err := store.LadoDispatchSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	settings.LowerWorkerPriority = false
	if _, err := store.SetLadoDispatchSettings(ctx, settings, domain.LadoAuditEvent{At: now, Actor: "test", Action: "dispatch.settings_changed", SubjectKind: "dispatch_settings", SubjectID: "global"}); err != nil {
		t.Fatalf("turn the setting off: %v", err)
	}
	want(false)

	// The daemon's real session manager keeps the source.
	manager := sessionmanager.New(sessionmanager.Deps{Store: store, DataDir: t.TempDir()})
	wireLadoLowPriorityTo(manager, store, func(reviewcore.LadoReviewerLowPriority) {}, ladoRoutineTestLog())
	if reflect.ValueOf(manager).Elem().FieldByName("ladoLowPriority").IsNil() {
		t.Fatal("*sessionmanager.Manager did not keep the priority source")
	}

	var logged bytes.Buffer
	wireLadoLowPriorityTo(struct{}{}, store, func(reviewcore.LadoReviewerLowPriority) {}, slog.New(slog.NewTextHandler(&logged, nil)))
	if !strings.Contains(logged.String(), "level=ERROR") {
		t.Fatalf("a session manager without the setter logged %q, want an error", logged.String())
	}
}

// daemon.go wires the setting right after the routine settings; without the
// line every worker runs at the normal priority and nothing else fails.
func TestDaemonWiresTheLadoWorkerPriority(t *testing.T) {
	src, err := os.ReadFile("daemon.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "wireLadoLowPriority(wiredSessMgr, store, log)") {
		t.Error("daemon.go lost wireLadoLowPriority: LADO's workers would run at the normal CPU priority")
	}
	wiring, err := os.ReadFile("lado_low_priority_wiring.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(wiring), "wireLadoLowPriorityTo(sessions, store, reviewcore.SetLadoReviewerLowPriority, log)") {
		t.Error("wireLadoLowPriority no longer hands the reviewer's setter: reviewers of LADO workers would run at the normal priority")
	}
}
