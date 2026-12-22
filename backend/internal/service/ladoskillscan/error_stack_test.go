package ladoskillscan

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

// A missing file is an error that keeps its origin stack and still matches
// os.ErrNotExist, so the caller can tell "not written yet" from a failure.
func TestErrorCarriesOriginStack(t *testing.T) {
	prev := State{Offset: 42}
	_, next, err := Scan(context.Background(), filepath.Join(t.TempDir(), "gone.jsonl"), KindClaude, nil, prev)
	errorstest.RequireOriginStack(t, err, "service/ladoskillscan")
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want os.ErrNotExist", err)
	}
	if next.Offset != 42 || next.Pending != nil {
		t.Fatalf("next = %+v, want prev kept", next)
	}
}
