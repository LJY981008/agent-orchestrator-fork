package ladoworkspaceassets

import (
	"context"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func TestErrorCarriesOriginStack(t *testing.T) {
	// The root is not a repository, so git check-ignore fails.
	_, err := rootIgnores(context.Background(), t.TempDir(), []string{"notes"})
	errorstest.RequireOriginStack(t, err, "service/ladoworkspaceassets")
}
