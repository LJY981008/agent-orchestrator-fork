package ladorelay

import (
	"context"
	"errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

// unreadableTasks is a store whose tasks cannot be read.
type unreadableTasks struct {
	*fakeStore
	err error
}

func (s unreadableTasks) LadoTask(context.Context, domain.LadoTaskID) (domain.LadoTask, bool, error) {
	return domain.LadoTask{}, false, s.err
}

func TestErrorCarriesOriginStack(t *testing.T) {
	readErr := errors.New("task store unreadable")
	svc := New(Deps{Store: unreadableTasks{fakeStore: &fakeStore{}, err: readErr}})
	_, err := svc.List(context.Background(), testTask)
	errorstest.RequireOriginStack(t, err, "service/ladorelay")
	if !errors.Is(err, readErr) {
		t.Fatalf("lost the read error: %v", err)
	}
}
