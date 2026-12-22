package store

// LADO fork: the active tracked PRs that share a provider number (issue
// #175). ActionService.ResolveComments narrows them by the calling session
// and the review thread ids when a number is open in more than one
// repository.

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// ListActivePRsByNumber returns every tracked PR with the provider number that
// is neither merged nor closed, newest observation first.
func (s *Store) ListActivePRsByNumber(ctx context.Context, number int) ([]domain.PullRequest, error) {
	if number <= 0 {
		return nil, nil
	}
	rows, err := s.qr.LadoListActivePRsByNumber(ctx, int64(number))
	if err != nil {
		return nil, errors.Errorf("list active prs by number %d: %w", number, err)
	}
	out := make([]domain.PullRequest, 0, len(rows))
	for _, row := range rows {
		out = append(out, prRowFromGen(row))
	}
	return out, nil
}
