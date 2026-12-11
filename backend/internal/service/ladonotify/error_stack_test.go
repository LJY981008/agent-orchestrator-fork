package ladonotify

import (
	"context"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

var errNoOrchestrator = errors.New("orchestrator lookup failed")

// lookupFailingOrchestrators fails every orchestrator lookup.
type lookupFailingOrchestrators struct{ *fakeOrchestrators }

func (lookupFailingOrchestrators) Orchestrator(context.Context, domain.ProjectID) (domain.SessionID, domain.ActivityState, bool, error) {
	return "", "", false, errNoOrchestrator
}

func TestErrorCarriesOriginStack(t *testing.T) {
	f := newFixture()
	f.svc.deps.Orchestrators = lookupFailingOrchestrators{f.orch}
	f.store.notices = []domain.LadoOrchestratorNotice{{ID: 1, ProjectID: "proj-1", Key: "k", Text: "notice", OccurredAt: t0, CreatedAt: t0}}
	err := f.svc.send(context.Background(), f.store.notices, f.now)
	errorstest.RequireOriginStack(t, err, "service/ladonotify")
	errorstest.RequireStackless(t, errNoOrchestrator)
	if !errors.Is(err, errNoOrchestrator) {
		t.Fatalf("lost the lookup error: %v", err)
	}
}
