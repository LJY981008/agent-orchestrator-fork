package ladoask

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func TestErrorCarriesOriginStack(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("w1", project, execID)
	f.store.report("w1", domain.ReportNeedsInput, note, t0.Add(time.Minute))
	f.store.fail = "add"
	_, err := f.Resolve(context.Background(), project, "w1", domain.LadoNeedsInputAskKey(note))
	errorstest.RequireOriginStack(t, err, "service/ladoask")
	if !errors.Is(err, errStore) {
		t.Fatalf("lost the store cause: %v", err)
	}
}
