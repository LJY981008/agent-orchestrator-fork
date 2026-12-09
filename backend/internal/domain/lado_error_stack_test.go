package domain

import (
	"errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func TestLadoErrorCarriesOriginStack(t *testing.T) {
	settings := DefaultLadoDispatchSettings()
	settings.MaxConcurrent = 0
	err := settings.Validate()
	errorstest.RequireOriginStack(t, err, "domain")
	errorstest.RequireStackless(t, ErrLadoDispatchSettingsInvalid)
	if !errors.Is(err, ErrLadoDispatchSettingsInvalid) {
		t.Fatalf("lost the dispatch settings sentinel: %v", err)
	}
}
