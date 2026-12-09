package ladogate_test

import (
	"context"
	"errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/ports"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func TestErrorCarriesOriginStack(t *testing.T) {
	readErr := errors.New("session store unreadable")
	gate := newGate(fakeSettings{}, fakeSessions{err: readErr})
	err := gate.AuthorizeSend(context.Background(), "lado-1", ports.SendOriginSession)
	errorstest.RequireOriginStack(t, err, "service/ladogate")
	if !errors.Is(err, readErr) {
		t.Fatalf("lost the read error: %v", err)
	}
}
