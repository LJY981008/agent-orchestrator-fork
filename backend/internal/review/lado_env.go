package review

// LADO fork: the environment values LADO puts on an AO reviewer. Every Claude
// Code reviewer gets the account dialog switch (issue #120), with or without
// a source; a reviewer of a project in LADO mode also gets the source's
// values (issue #42): the compact window. A reviewer starts outside the
// session manager, so it gets them here. Without a source a reviewer gets
// only the fixed values.

import (
	"context"
	"log/slog"
	"runtime"
	"strings"
	"sync/atomic"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// LadoReviewerEnv returns the environment values LADO puts on a reviewer of
// the project on harness, nil for none.
type LadoReviewerEnv func(ctx context.Context, project domain.ProjectID, harness domain.AgentHarness) (map[string]string, error)

var ladoReviewerEnv atomic.Pointer[LadoReviewerEnv]

// SetLadoReviewerEnv installs the source of LADO's reviewer values; nil
// removes it. Launches that start after the call use it.
func SetLadoReviewerEnv(source LadoReviewerEnv) {
	if source == nil {
		ladoReviewerEnv.Store(nil)
		return
	}
	ladoReviewerEnv.Store(&source)
}

// applyLadoReviewerEnv sets LADO's values on the reviewer's environment.
// They win over the project's. The fixed values (domain.LadoClaudeFixedLaunchEnv)
// go on first and need no source. A source error is logged and adds nothing
// more: a review never waits on LADO.
func applyLadoReviewerEnv(ctx context.Context, spec LaunchSpec, env map[string]string) {
	if env == nil {
		return
	}
	applyLadoReviewerLowPriority(ctx, spec, env) // issue #248, lado_low_priority.go
	harness := domain.AgentHarness(spec.Harness)
	setLadoReviewerValues(env, domain.LadoClaudeFixedLaunchEnv(harness))
	source := ladoReviewerEnv.Load()
	if source == nil {
		return
	}
	values, err := (*source)(ctx, spec.ProjectID, harness)
	if err != nil {
		slog.Default().Warn("LADO could not read its values for a reviewer; the reviewer starts without them",
			"worker", spec.WorkerID, "harness", spec.Harness, "err", err)
		return
	}
	setLadoReviewerValues(env, values)
}

// setLadoReviewerValues puts values on env over what is there.
func setLadoReviewerValues(env, values map[string]string) {
	for key, value := range values {
		if runtime.GOOS == "windows" {
			// Environment names fold case there; one spelling must win.
			for existing := range env {
				if existing != key && strings.EqualFold(existing, key) {
					delete(env, existing)
				}
			}
		}
		env[key] = value
	}
}
