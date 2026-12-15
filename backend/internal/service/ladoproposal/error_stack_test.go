package ladoproposal

import (
	"errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func TestErrorCarriesOriginStack(t *testing.T) {
	var out critiqueOutput
	err := parseReply("no JSON here", &out)
	errorstest.RequireOriginStack(t, err, "service/ladoproposal")
	errorstest.RequireStackless(t, errBadOutput)
	errorstest.RequireStackless(t, errAgentUnsupported)
	if !errors.Is(err, errBadOutput) {
		t.Fatalf("lost the cause: %v", err)
	}
}
