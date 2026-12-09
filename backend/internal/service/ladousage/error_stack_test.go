package ladousage

import (
	"context"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

var errListFailed = errors.New("list failed")

// listFailingStore fails the read of the tasks to observe.
type listFailingStore struct{ *fakeStore }

func (listFailingStore) ListLadoTasksToObserve(context.Context) ([]domain.LadoTask, error) {
	return nil, errListFailed
}

func TestErrorCarriesOriginStack(t *testing.T) {
	svc := New(Deps{Store: listFailingStore{newFakeStore()}, Usage: fakeUsage{}, Log: quietLog()})
	err := svc.CountCompactions(context.Background())
	errorstest.RequireOriginStack(t, err, "service/ladousage")
	errorstest.RequireStackless(t, errListFailed)
	if !errors.Is(err, errListFailed) {
		t.Fatalf("lost the store error: %v", err)
	}
}
