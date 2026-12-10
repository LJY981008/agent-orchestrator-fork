package ladoupstream

import (
	"context"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func TestErrorCarriesOriginStack(t *testing.T) {
	_, err := ExecGit{}.CountCommits(context.Background(), t.TempDir(), "x", "y")
	errorstest.RequireOriginStack(t, err, "service/ladoupstream")
}
