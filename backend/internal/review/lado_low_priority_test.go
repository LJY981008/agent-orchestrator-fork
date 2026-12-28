package review

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// Only a reviewer of a LADO worker starts with AO_LADO_LOW_PRIORITY (issue
// #248). A reviewer of a person's session loses the mark its project's
// environment sets, and a failing or missing source leaves every reviewer
// unmarked while the review goes on.
func TestOnlyAReviewerOfALadoWorkerIsMarkedForLowPriority(t *testing.T) {
	t.Cleanup(func() { SetLadoReviewerLowPriority(nil) })
	var asked []domain.SessionID
	SetLadoReviewerLowPriority(func(_ context.Context, worker domain.SessionID) (bool, error) {
		asked = append(asked, worker)
		return worker == "lado-worker", nil
	})
	spec := func(worker domain.SessionID) LaunchSpec {
		s := launchSpec()
		s.WorkerID = worker
		s.ProjectEnv = map[string]string{domain.LadoLowPriorityEnv: "1"}
		return s
	}

	if env := launchReviewerEnv(t, spec("lado-worker")); env[domain.LadoLowPriorityEnv] != domain.LadoLowPriorityOn {
		t.Fatalf("reviewer of a LADO worker: %s = %q, want %q", domain.LadoLowPriorityEnv, env[domain.LadoLowPriorityEnv], domain.LadoLowPriorityOn)
	}
	if env := launchReviewerEnv(t, spec("mer-1")); hasEnv(env, domain.LadoLowPriorityEnv) {
		t.Fatalf("reviewer of a person's session: %s = %q, want unset", domain.LadoLowPriorityEnv, env[domain.LadoLowPriorityEnv])
	}
	if !slices.Equal(asked, []domain.SessionID{"lado-worker", "mer-1"}) {
		t.Fatalf("the source was asked about %v, want each worker once", asked)
	}

	SetLadoReviewerLowPriority(func(context.Context, domain.SessionID) (bool, error) {
		return true, errors.New("the store is closed")
	})
	if env := launchReviewerEnv(t, spec("lado-worker")); hasEnv(env, domain.LadoLowPriorityEnv) {
		t.Fatalf("a failing source: %s = %q, want unset", domain.LadoLowPriorityEnv, env[domain.LadoLowPriorityEnv])
	}

	SetLadoReviewerLowPriority(nil)
	if env := launchReviewerEnv(t, spec("lado-worker")); hasEnv(env, domain.LadoLowPriorityEnv) {
		t.Fatalf("no source: %s = %q, want unset", domain.LadoLowPriorityEnv, env[domain.LadoLowPriorityEnv])
	}
}

func hasEnv(env map[string]string, key string) bool {
	_, ok := env[key]
	return ok
}
