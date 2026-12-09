package ladotask

import (
	"errors"
	"testing"

	githubtracker "github.com/aoagents/agent-orchestrator/backend/internal/adapters/tracker/github"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func TestErrorCarriesOriginStack(t *testing.T) {
	err := issueReadFailed(domain.IssueID("github:acme/repo#1"), githubtracker.ErrNotFound)
	errorstest.RequireOriginStack(t, err, "service/ladotask")
	errorstest.RequireStackless(t, domain.ErrLadoIssueNotFound)
	errorstest.RequireStackless(t, ErrOrchestratorGone)
	if !errors.Is(err, domain.ErrLadoIssueNotFound) {
		t.Fatalf("lost the issue-not-found sentinel: %v", err)
	}
}
