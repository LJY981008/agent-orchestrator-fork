package ladopolicy

import (
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func TestErrorCarriesOriginStack(t *testing.T) {
	_, err := projectRelativeFile(t.TempDir(), "../outside.md")
	errorstest.RequireOriginStack(t, err, "service/ladopolicy")
}
