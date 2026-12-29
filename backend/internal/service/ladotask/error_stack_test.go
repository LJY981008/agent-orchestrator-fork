package ladotask

import (
	"errors"
	"testing"

	githubtracker "github.com/aoagents/agent-orchestrator/backend/internal/adapters/tracker/github"
	gitlabtracker "github.com/aoagents/agent-orchestrator/backend/internal/adapters/tracker/gitlab"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func TestErrorCarriesOriginStack(t *testing.T) {
	err := New(Deps{IssueNotFound: trackerIssueNotFound}).issueReadFailed(domain.IssueID("github:acme/repo#1"), githubtracker.ErrNotFound)
	errorstest.RequireOriginStack(t, err, "service/ladotask")
	errorstest.RequireStackless(t, domain.ErrLadoIssueNotFound)
	errorstest.RequireStackless(t, ErrOrchestratorGone)
	if !errors.Is(err, domain.ErrLadoIssueNotFound) {
		t.Fatalf("lost the issue-not-found sentinel: %v", err)
	}
}

// trackerIssueNotFound is the daemon's Deps.IssueNotFound.
func trackerIssueNotFound(err error) bool {
	return errors.Is(err, githubtracker.ErrNotFound) || errors.Is(err, gitlabtracker.ErrNotFound)
}
