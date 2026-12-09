package ladoknowledge

import (
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func TestErrorCarriesOriginStack(t *testing.T) {
	// A folder is not a regular file, so reading it as a note fails here.
	_, err := readRegular(t.TempDir(), 1024)
	errorstest.RequireOriginStack(t, err, "service/ladoknowledge")
}
