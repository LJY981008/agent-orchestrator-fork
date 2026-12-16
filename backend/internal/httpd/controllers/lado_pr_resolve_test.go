package controllers_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	prsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/pr"
)

// TestLadoPRResolveAmbiguousNumberNamesRepositories: a number open in two
// repositories is still 422 PR_PRECONDITIONS_UNMET, and the answer names
// both repositories (#175).
func TestLadoPRResolveAmbiguousNumberNamesRepositories(t *testing.T) {
	repos := []string{"github.com/acme/widgets", "gitlab.example.com/group/app"}
	svc := &fakePRService{resolveErr: fmt.Errorf("resolve: %w", &prsvc.LadoAmbiguousPRNumberError{Number: 42, Repositories: repos})}
	srv := newPRTestServer(t, svc)

	body, status, headers := doRequest(t, srv, "POST", "/api/v1/prs/42/resolve-comments", "")
	assertJSON(t, headers)
	assertErrorCode(t, body, status, http.StatusUnprocessableEntity, "PR_PRECONDITIONS_UNMET")
	apiErr := decodeLadoAPIError(t, body)
	for _, repo := range repos {
		if !strings.Contains(apiErr.Message, repo) {
			t.Fatalf("message %q does not name %s", apiErr.Message, repo)
		}
	}
	got, _ := apiErr.Details["repositories"].([]any)
	gotNames := make([]string, 0, len(got))
	for _, name := range got {
		s, _ := name.(string)
		gotNames = append(gotNames, s)
	}
	if !slices.Equal(gotNames, repos) {
		t.Fatalf("details.repositories = %v, want %v", apiErr.Details["repositories"], repos)
	}
}

// TestLadoPRResolvePlainPreconditionKeepsMessage: other precondition
// refusals keep upstream's message and carry no repositories.
func TestLadoPRResolvePlainPreconditionKeepsMessage(t *testing.T) {
	svc := &fakePRService{resolveErr: fmt.Errorf("%w: pull request number 42 is tracked in multiple active repositories", prsvc.ErrPRPreconditions)}
	srv := newPRTestServer(t, svc)

	body, status, _ := doRequest(t, srv, "POST", "/api/v1/prs/42/resolve-comments", "")
	assertErrorCode(t, body, status, http.StatusUnprocessableEntity, "PR_PRECONDITIONS_UNMET")
	apiErr := decodeLadoAPIError(t, body)
	if apiErr.Message != "PR merge preconditions are not met" {
		t.Fatalf("message = %q, want upstream's", apiErr.Message)
	}
	if _, ok := apiErr.Details["repositories"]; ok {
		t.Fatalf("details = %v, want no repositories", apiErr.Details)
	}
}
