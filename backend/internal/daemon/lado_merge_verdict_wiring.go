package daemon

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/cdc"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/observe/sentryobs"
)

const (
	ladoMergeNoticeRetry = 30 * time.Second
	ladoMergeNoticeLimit = 10000
)

type ladoMergeNoticeLifecycle interface {
	RejudgeLadoMerge(ctx context.Context, ids []domain.SessionID) error
	ResolveHeldLadoMerges(ctx context.Context, ids []domain.SessionID) error
}

type ladoMergeNoticeExecutions interface {
	ListLadoExecutionsToVerify(ctx context.Context, limit int) ([]domain.LadoExecution, error)
}

// ladoMergeNotices re-judges the ready-to-merge notices of sessions whose
// LADO facts changed (issue #267). Observe only queues; one goroutine works.
type ladoMergeNotices struct {
	lifecycle  ladoMergeNoticeLifecycle
	executions ladoMergeNoticeExecutions
	retry      time.Duration
	log        *slog.Logger

	mu      sync.Mutex
	pending map[domain.SessionID]bool
	all     bool
	wake    chan struct{}
}

func newLadoMergeNotices(lc ladoMergeNoticeLifecycle, executions ladoMergeNoticeExecutions, retry time.Duration, log *slog.Logger) *ladoMergeNotices {
	return &ladoMergeNotices{
		lifecycle: lc, executions: executions, retry: retry, log: log,
		pending: map[domain.SessionID]bool{}, wake: make(chan struct{}, 1),
	}
}

type ladoMergeEventPayload struct {
	Kind      string `json:"kind"`
	SessionID string `json:"sessionId"`
	Op        string `json:"op"`
}

// Observe queues the session of a lado_execution or lado_db_change change; a
// database change setting without a session queues every execution.
func (n *ladoMergeNotices) Observe(ev cdc.Event) {
	if ev.Type != cdc.EventSessionUpdated || len(ev.Payload) == 0 {
		return
	}
	var payload ladoMergeEventPayload
	if json.Unmarshal(ev.Payload, &payload) != nil {
		return
	}
	if payload.Kind != "lado_execution" && payload.Kind != "lado_db_change" {
		return
	}
	n.mu.Lock()
	switch {
	case payload.SessionID != "":
		n.pending[domain.SessionID(payload.SessionID)] = true
	case payload.Kind == "lado_db_change" && payload.Op == "settings":
		n.all = true
	default:
		n.mu.Unlock()
		return
	}
	n.mu.Unlock()
	select {
	case n.wake <- struct{}{}:
	default:
	}
}

// Start runs the startup pass, again after n.retry while it cannot read, and
// the queued changes until ctx ends.
func (n *ladoMergeNotices) Start(ctx context.Context) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer sentryobs.RecoverBackground()
		retry := time.NewTimer(0)
		defer retry.Stop()
		startup := true
		for {
			select {
			case <-ctx.Done():
				return
			case <-retry.C:
				if !startup {
					continue
				}
				if err := n.startupPass(ctx); err != nil {
					if ctx.Err() == nil {
						n.log.Warn("LADO merge notices: startup pass", "err", err, "retry", n.retry)
						retry.Reset(n.retry)
					}
					continue
				}
				startup = false
			case <-n.wake:
				n.drain(ctx)
			}
		}
	}()
	return done
}

func (n *ladoMergeNotices) startupPass(ctx context.Context) error {
	ids, err := n.executionSessions(ctx)
	if err != nil {
		return err
	}
	return n.lifecycle.ResolveHeldLadoMerges(ctx, ids)
}

func (n *ladoMergeNotices) drain(ctx context.Context) {
	n.mu.Lock()
	all := n.all
	ids := make([]domain.SessionID, 0, len(n.pending))
	for id := range n.pending {
		ids = append(ids, id)
	}
	n.pending, n.all = map[domain.SessionID]bool{}, false
	n.mu.Unlock()
	if all {
		every, err := n.executionSessions(ctx)
		if err != nil {
			n.log.Warn("LADO merge notices: list executions", "err", err)
		}
		ids = appendNewSessionIDs(ids, every)
	}
	if err := n.lifecycle.RejudgeLadoMerge(ctx, ids); err != nil && ctx.Err() == nil {
		n.log.Warn("LADO merge notices: re-judge", "sessions", len(ids), "err", err)
	}
}

func (n *ladoMergeNotices) executionSessions(ctx context.Context) ([]domain.SessionID, error) {
	executions, err := n.executions.ListLadoExecutionsToVerify(ctx, ladoMergeNoticeLimit)
	if err != nil {
		return nil, err
	}
	ids := make([]domain.SessionID, 0, len(executions))
	for _, e := range executions {
		ids = append(ids, e.SessionID)
	}
	return appendNewSessionIDs(nil, ids), nil
}

func appendNewSessionIDs(ids, more []domain.SessionID) []domain.SessionID {
	seen := make(map[domain.SessionID]bool, len(ids)+len(more))
	for _, id := range ids {
		seen[id] = true
	}
	for _, id := range more {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}
