package ladowatch

import (
	"context"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func TestErrorCarriesOriginStack(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.task(context.Background(), &tickPass{tasks: map[domain.LadoTaskID]domain.LadoTask{}}, "task-missing")
	errorstest.RequireOriginStack(t, err, "service/ladowatch")
}
