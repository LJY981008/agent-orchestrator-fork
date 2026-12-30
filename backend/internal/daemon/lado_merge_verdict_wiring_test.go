package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/cdc"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

type fakeLadoMergeLifecycle struct {
	resolveFails int
	resolved     chan []domain.SessionID
	rejudged     chan []domain.SessionID
}

func (f *fakeLadoMergeLifecycle) ResolveHeldLadoMerges(_ context.Context, ids []domain.SessionID) error {
	if f.resolveFails > 0 {
		f.resolveFails--
		return errors.New("database is locked")
	}
	f.resolved <- ids
	return nil
}

func (f *fakeLadoMergeLifecycle) RejudgeLadoMerge(_ context.Context, ids []domain.SessionID) error {
	f.rejudged <- ids
	return nil
}

type fakeLadoMergeExecutions struct {
	mu    sync.Mutex
	fails int
	calls int
	ids   []domain.SessionID
}

func (f *fakeLadoMergeExecutions) ListLadoExecutionsToVerify(context.Context, int) ([]domain.LadoExecution, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.fails > 0 {
		f.fails--
		return nil, errors.New("database is locked")
	}
	out := make([]domain.LadoExecution, 0, len(f.ids))
	for _, id := range f.ids {
		out = append(out, domain.LadoExecution{SessionID: id})
	}
	return out, nil
}

func ladoMergeEvent(t *testing.T, payload map[string]any) cdc.Event {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return cdc.Event{Type: cdc.EventSessionUpdated, ProjectID: "p1", Payload: raw}
}

func receiveSessionIDs(t *testing.T, ch <-chan []domain.SessionID) []domain.SessionID {
	t.Helper()
	select {
	case ids := <-ch:
		out := slices.Clone(ids)
		slices.Sort(out)
		return out
	case <-time.After(5 * time.Second):
		t.Fatal("no call within 5s")
		return nil
	}
}

func startLadoMergeNotices(t *testing.T, n *ladoMergeNotices) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := n.Start(ctx)
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

func TestLadoMergeNoticesStartupPassRetriesUntilItResolves(t *testing.T) {
	lc := &fakeLadoMergeLifecycle{resolveFails: 1, resolved: make(chan []domain.SessionID, 4), rejudged: make(chan []domain.SessionID, 4)}
	executions := &fakeLadoMergeExecutions{fails: 2, ids: []domain.SessionID{"lado-2", "lado-1", "lado-2"}}
	startLadoMergeNotices(t, newLadoMergeNotices(lc, executions, time.Millisecond, slog.New(slog.DiscardHandler)))

	if got := receiveSessionIDs(t, lc.resolved); !slices.Equal(got, []domain.SessionID{"lado-1", "lado-2"}) {
		t.Fatalf("startup pass resolved %v, want each execution session once", got)
	}
	executions.mu.Lock()
	calls := executions.calls
	executions.mu.Unlock()
	if calls != 4 {
		t.Fatalf("executions read %d times, want 2 failed reads, 1 failed resolve and 1 success", calls)
	}
	select {
	case ids := <-lc.resolved:
		t.Fatalf("startup pass ran again for %v after it succeeded", ids)
	case <-time.After(20 * time.Millisecond):
	}
}

func TestLadoMergeNoticesRejudgeSessionsOfLadoChanges(t *testing.T) {
	lc := &fakeLadoMergeLifecycle{resolved: make(chan []domain.SessionID, 4), rejudged: make(chan []domain.SessionID, 4)}
	executions := &fakeLadoMergeExecutions{ids: []domain.SessionID{"lado-3", "lado-1"}}
	n := newLadoMergeNotices(lc, executions, time.Hour, slog.New(slog.DiscardHandler))
	n.Observe(ladoMergeEvent(t, map[string]any{"kind": "lado_execution", "sessionId": "lado-1"}))
	n.Observe(ladoMergeEvent(t, map[string]any{"kind": "lado_db_change", "projectId": "p1", "sessionId": "lado-2", "op": "run"}))
	n.Observe(ladoMergeEvent(t, map[string]any{"kind": "lado_execution", "sessionId": "lado-1"}))
	n.Observe(ladoMergeEvent(t, map[string]any{"kind": "lado_execution", "sessionId": nil}))
	n.Observe(ladoMergeEvent(t, map[string]any{"kind": "lado_plan", "sessionId": "other"}))
	n.Observe(cdc.Event{Type: cdc.EventPRUpdated, SessionID: "pr-only"})
	startLadoMergeNotices(t, n)

	if got := receiveSessionIDs(t, lc.rejudged); !slices.Equal(got, []domain.SessionID{"lado-1", "lado-2"}) {
		t.Fatalf("re-judged %v, want the payload sessions of both LADO kinds in one pass", got)
	}
	receiveSessionIDs(t, lc.resolved)

	for _, op := range []string{"application", "run", "settings"} {
		n.Observe(ladoMergeEvent(t, map[string]any{"kind": "lado_db_change", "projectId": "p1", "sessionId": nil, "op": op}))
		if got := receiveSessionIDs(t, lc.rejudged); !slices.Equal(got, []domain.SessionID{"lado-1", "lado-3"}) {
			t.Fatalf("%s change without a session re-judged %v, want every execution session", op, got)
		}
	}

	burst := &fakeLadoMergeLifecycle{resolved: make(chan []domain.SessionID, 4), rejudged: make(chan []domain.SessionID, 4)}
	coalesced := newLadoMergeNotices(burst, executions, time.Hour, slog.New(slog.DiscardHandler))
	coalesced.Observe(ladoMergeEvent(t, map[string]any{"kind": "lado_db_change", "projectId": "p1", "sessionId": nil, "op": "application"}))
	coalesced.Observe(ladoMergeEvent(t, map[string]any{"kind": "lado_db_change", "projectId": "p1", "sessionId": nil, "op": "run"}))
	coalesced.Observe(ladoMergeEvent(t, map[string]any{"kind": "lado_db_change", "projectId": "p1", "sessionId": "lado-2", "op": "run"}))
	startLadoMergeNotices(t, coalesced)

	if got := receiveSessionIDs(t, burst.rejudged); !slices.Equal(got, []domain.SessionID{"lado-1", "lado-2", "lado-3"}) {
		t.Fatalf("queued changes re-judged %v, want each session once in one pass", got)
	}
	select {
	case ids := <-burst.rejudged:
		t.Fatalf("queued changes re-judged again for %v", ids)
	case <-time.After(20 * time.Millisecond):
	}
}
