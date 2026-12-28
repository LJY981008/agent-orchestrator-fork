package review

// LADO fork (issue #248): an AO reviewer of a LADO worker starts at a lower
// CPU priority, like the worker. The reviewer's launcher (the chat host or
// `ao agent-process supervise`) reads domain.LadoLowPriorityEnv and lowers
// itself before it starts the agent (internal/ladopriority).

import (
	"context"
	"log/slog"
	"runtime"
	"strings"
	"sync/atomic"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// LadoReviewerLowPriority reports whether a reviewer of worker starts at a
// lower CPU priority: worker is a session LADO started and LADO's worker
// priority setting is on. An error leaves the reviewer at the normal one.
type LadoReviewerLowPriority func(ctx context.Context, worker domain.SessionID) (bool, error)

var ladoReviewerLowPriority atomic.Pointer[LadoReviewerLowPriority]

// SetLadoReviewerLowPriority installs the source of the reviewer's priority;
// nil removes it. Launches that start after the call use it.
func SetLadoReviewerLowPriority(source LadoReviewerLowPriority) {
	if source == nil {
		ladoReviewerLowPriority.Store(nil)
		return
	}
	ladoReviewerLowPriority.Store(&source)
}

// applyLadoReviewerLowPriority removes the mark from env, the project's
// spelling included, then sets it when the source says so. The project's
// environment, merged in before, can therefore never lower the reviewer of
// a person's session. A source error is logged and leaves the mark off.
func applyLadoReviewerLowPriority(ctx context.Context, spec LaunchSpec, env map[string]string) {
	for key := range env {
		if key == domain.LadoLowPriorityEnv || (runtime.GOOS == "windows" && strings.EqualFold(key, domain.LadoLowPriorityEnv)) {
			delete(env, key)
		}
	}
	source := ladoReviewerLowPriority.Load()
	if source == nil || spec.WorkerID == "" {
		return
	}
	on, err := (*source)(ctx, spec.WorkerID)
	if err != nil {
		slog.Default().Warn("LADO could not tell whether a reviewer's worker runs at a lower CPU priority; the reviewer starts at the normal one",
			"worker", spec.WorkerID, "err", err)
		return
	}
	if on {
		env[domain.LadoLowPriorityEnv] = domain.LadoLowPriorityOn
	}
}
