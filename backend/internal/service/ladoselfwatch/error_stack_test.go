package ladoselfwatch

import (
	"context"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func TestErrorCarriesOriginStack(t *testing.T) {
	h := fileNewHarness(t)
	_, err := h.svc.SubmitReport(context.Background(), 9, fileSession, fileReport(9, "", false))
	errorstest.RequireOriginStack(t, err, "service/ladoselfwatch")
	errorstest.RequireStackless(t, domain.ErrLadoSelfIncidentNotFound)
	errorstest.RequireStackless(t, domain.ErrLadoSelfIncidentChanged)
	if !errors.Is(err, domain.ErrLadoSelfIncidentNotFound) {
		t.Fatalf("lost the not-found sentinel: %v", err)
	}

	h.analyzing(1)
	_, err = h.svc.SubmitReport(context.Background(), 1, "another-session", fileReport(1, "", false))
	errorstest.RequireOriginStack(t, err, "service/ladoselfwatch")
	if !errors.Is(err, domain.ErrLadoSelfIncidentChanged) {
		t.Fatalf("lost the changed sentinel: %v", err)
	}
}
