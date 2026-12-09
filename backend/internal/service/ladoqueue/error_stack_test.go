package ladoqueue

import (
	"context"
	"errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func TestErrorCarriesOriginStack(t *testing.T) {
	_, err := execPartGit{}.Merge(context.Background(), t.TempDir(), "not-a-commit", "also-not", "merge")
	errorstest.RequireOriginStack(t, err, "service/ladoqueue")
	errorstest.RequireStackless(t, errMergeConflict)
	if errors.Is(err, errMergeConflict) {
		t.Fatalf("a refused merge reads as a conflict: %v", err)
	}
}
