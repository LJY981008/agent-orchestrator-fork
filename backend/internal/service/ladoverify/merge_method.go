package ladoverify

// LADO fork, #136: the merge method of an upstream sync PR
// (docs/LJY-PRD/TDD.md §7.2). A sync PR merged with squash loses the
// upstream's history (#131), so AO's merge, when no method was asked for,
// merges the PR of an approved upstream sync record with a merge commit. A
// method the developer chose stays as it is.

import (
	"context"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

var _ ports.LadoMergeMethodAdvisor = (*Service)(nil)

// DefaultMergeMethod implements ports.LadoMergeMethodAdvisor: "merge" when pr
// is LADO's, approved at headSHA into the branch it merges into, and the
// approved execution's record of that head verified an upstream sync
// (domain.LadoVerification.UpstreamSync); empty otherwise. A read that fails
// returns the merge gate's failure, and AO does not merge.
func (s *Service) DefaultMergeMethod(ctx context.Context, pr domain.PullRequest, headSHA string) (string, error) {
	head := strings.ToLower(strings.TrimSpace(headSHA))
	if head == "" {
		return "", nil
	}
	isLado, approvals, err := s.ladoPRApprovals(ctx, pr, head)
	switch {
	case err != nil:
		return "", s.mergeGateFailed(pr, head, err)
	case !isLado:
		return "", nil
	}
	approval, ok := domain.LadoApprovalFor(approvals, pr.TargetBranch)
	if !ok {
		return "", nil
	}
	record, found, err := s.deps.Store.GetLadoVerification(ctx, approval.ExecutionSessionID, head)
	switch {
	case err != nil:
		return "", s.mergeGateFailed(pr, head, err)
	case !found:
		return "", nil
	}
	sync, err := record.UpstreamSync()
	switch {
	case err != nil:
		return "", s.mergeGateFailed(pr, head, err)
	case sync:
		return string(ports.SCMMergeMerge), nil
	}
	return "", nil
}
