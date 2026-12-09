package ladosetup

import (
	"errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func TestErrorCarriesOriginStack(t *testing.T) {
	err := checkAcceptable("LADO_SETUP_UNKNOWN")
	errorstest.RequireOriginStack(t, err, "service/ladosetup")
	errorstest.RequireStackless(t, ErrConflictNotAcceptable)
	if !errors.Is(err, ErrConflictNotAcceptable) {
		t.Fatalf("lost the not-acceptable sentinel: %v", err)
	}
}
