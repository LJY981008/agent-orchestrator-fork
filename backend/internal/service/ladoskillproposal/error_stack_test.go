package ladoskillproposal

import (
	"errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func TestErrorCarriesOriginStack(t *testing.T) {
	var out map[string]any
	err := parseReply("no JSON here", &out)
	errorstest.RequireOriginStack(t, err, "service/ladoskillproposal")
	if !errors.Is(err, errBadOutput) {
		t.Fatalf("lost the cause: %v", err)
	}
	for _, sentinel := range []error{errBadOutput, errTooLarge, errAgentUnsupported, errStopped} {
		errorstest.RequireStackless(t, sentinel)
	}
}
