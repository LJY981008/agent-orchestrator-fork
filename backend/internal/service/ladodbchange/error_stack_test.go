package ladodbchange

import (
	"context"
	"errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func TestErrorCarriesOriginStack(t *testing.T) {
	repo := newTestRepo(t, map[string]string{"keep.txt": "x\n"})
	_, err := ExecGit{}.RevParse(context.Background(), repo.dir, "refs/remotes/origin/nope")
	errorstest.RequireOriginStack(t, err, "service/ladodbchange")
	errorstest.RequireStackless(t, ErrRefNotFound)
	if !errors.Is(err, ErrRefNotFound) {
		t.Fatalf("lost the missing ref sentinel: %v", err)
	}
}
