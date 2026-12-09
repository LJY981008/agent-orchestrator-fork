package ladoconnect

import (
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func TestErrorCarriesOriginStack(t *testing.T) {
	_, _, err := CredentialHost("https://example.com/repo")
	errorstest.RequireOriginStack(t, err, "service/ladoconnect")
}
