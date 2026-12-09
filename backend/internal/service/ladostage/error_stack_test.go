package ladostage

import (
	"context"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func TestErrorCarriesOriginStack(t *testing.T) {
	read := New(Deps{}).readCatalog(context.Background(), domain.HarnessClaudeCode, "proj-1", false)
	errorstest.RequireOriginStack(t, read.err, "service/ladostage")
}
