package pr

// LADO fork, #175: resolve-comments takes only a provider number, and the
// same number can be open in more than one tracked repository (a GitHub PR
// here, a GitLab MR there). lookupResolvePR hands that case to
// ladoNarrowResolvePR, which picks the PR the calling session owns, then the
// PR that holds the requested review thread ids, and refuses with the
// overlapping repositories only when neither picks one. The PR it picks still
// goes through the provider listing in ResolveComments, so an id of another
// PR is refused there as before.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/caller"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// ladoActivePRLister lists the active tracked PRs with a provider number. The
// daemon's sqlite store has it (store.ListActivePRsByNumber).
type ladoActivePRLister interface {
	ListActivePRsByNumber(context.Context, int) ([]domain.PullRequest, error)
}

// LadoAmbiguousPRNumberError says a provider number is open in more than one
// tracked repository and neither the calling session nor the review thread
// ids pick one. It is an ErrPRPreconditions.
type LadoAmbiguousPRNumberError struct {
	Number       int
	Repositories []string
}

func (e *LadoAmbiguousPRNumberError) Error() string {
	return fmt.Sprintf("pull request number %d is open in more than one repository (%s); run the command from the session that owns the pull request, or pass a review thread id from it",
		e.Number, strings.Join(e.Repositories, ", "))
}

// Is keeps errors.Is(err, ErrPRPreconditions) and the 422 mapping.
func (e *LadoAmbiguousPRNumberError) Is(target error) bool {
	return target == ErrPRPreconditions
}

// ladoNarrowResolvePR picks the one active PR with number that the call
// means, when more than one is active.
func (s *ActionService) ladoNarrowResolvePR(ctx context.Context, number int, commentIDs []string) (domain.PullRequest, error) {
	upstream := errors.Errorf("%w: pull request number %d is tracked in multiple active repositories", ErrPRPreconditions, number)
	lister, ok := s.resolve.(ladoActivePRLister)
	if !ok {
		return domain.PullRequest{}, upstream
	}
	candidates, err := lister.ListActivePRsByNumber(ctx, number)
	if err != nil {
		return domain.PullRequest{}, errors.Errorf("list active pull requests by number: %w", err)
	}
	switch len(candidates) {
	case 0:
		// The PRs merged or closed between the count and the list.
		return domain.PullRequest{}, upstream
	case 1:
		return candidates[0], nil
	}

	if session := caller.From(ctx); session != "" {
		var owned []domain.PullRequest
		for _, pr := range candidates {
			if string(pr.SessionID) == session {
				owned = append(owned, pr)
			}
		}
		if len(owned) == 1 {
			return owned[0], nil
		}
		if len(owned) > 1 {
			candidates = owned
		}
	}

	if ids := normalizeThreadIDs(commentIDs); len(ids) > 0 {
		var holding []domain.PullRequest
		for _, pr := range candidates {
			holds, err := s.ladoPRHoldsReviewIDs(ctx, pr.URL, ids)
			if err != nil {
				return domain.PullRequest{}, err
			}
			if holds {
				holding = append(holding, pr)
			}
		}
		if len(holding) == 1 {
			return holding[0], nil
		}
	}

	return domain.PullRequest{}, errors.Errorf("%w", &LadoAmbiguousPRNumberError{
		Number:       number,
		Repositories: ladoPRRepositories(candidates),
	})
}

// ladoPRHoldsReviewIDs reports whether every id is a review thread id or a
// comment id observed locally on the PR at prURL.
func (s *ActionService) ladoPRHoldsReviewIDs(ctx context.Context, prURL string, ids []string) (bool, error) {
	threads, err := s.resolve.ListPRReviewThreads(ctx, prURL)
	if err != nil {
		return false, errors.Errorf("load review threads of %s: %w", prURL, err)
	}
	comments, err := s.resolve.ListPRComments(ctx, prURL)
	if err != nil {
		return false, errors.Errorf("load comments of %s: %w", prURL, err)
	}
	known := make(map[string]struct{}, len(threads)+2*len(comments))
	for _, thread := range threads {
		if id := strings.TrimSpace(thread.ThreadID); id != "" {
			known[id] = struct{}{}
		}
	}
	for _, comment := range comments {
		for _, id := range []string{comment.ID, comment.ThreadID} {
			if id = strings.TrimSpace(id); id != "" {
				known[id] = struct{}{}
			}
		}
	}
	for _, id := range ids {
		if _, ok := known[id]; !ok {
			return false, nil
		}
	}
	return true, nil
}

// ladoPRRepositories names each PR's repository as <host>/<repo>, the URL
// when the repository is unknown, sorted and without repeats.
func ladoPRRepositories(prs []domain.PullRequest) []string {
	names := make([]string, 0, len(prs))
	for _, pr := range prs {
		repo := strings.Trim(strings.TrimSpace(pr.Repo), "/")
		host := strings.Trim(strings.TrimSpace(pr.Host), "/")
		switch {
		case repo == "":
			names = append(names, pr.URL)
		case host == "":
			names = append(names, repo)
		default:
			names = append(names, host+"/"+repo)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}
