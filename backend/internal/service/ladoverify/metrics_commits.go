package ladoverify

// LADO fork (#126, docs/LJY-PRD/TDD.md §5.13): what the review metrics read
// after a merge, to tell a revert or a fix that followed it. The base is read
// as the repository's remote-tracking ref was last fetched: the request does
// not fetch, and the metrics say that nothing after the tip's time is seen.

import (
	"cmp"
	"context"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// CommitsAfterMerge returns the first-parent commits of the base
// targetBranch from the merge commit mergeSHA (excluded) to the tip of the
// base's remote-tracking ref, oldest first, with the tip and its committer
// time. The base is read in the repository the execution session's PR at
// prURL is verified in (verifyRepo), from the execution's base remote
// (origin when it has none; the remote resolved for a PR in another
// repository than its issue). A merge commit that is not on the base, a
// missing ref or a git that cannot read dated commits fails.
func (s *Service) CommitsAfterMerge(ctx context.Context, session domain.SessionID, prURL, mergeSHA, targetBranch string) (domain.LadoMergedCommits, error) {
	dated, ok := s.deps.Git.(datedCommitter)
	if !ok {
		return domain.LadoMergedCommits{}, errors.New("read the commits after a merge: this git cannot read dated commits")
	}
	merge := strings.ToLower(strings.TrimSpace(mergeSHA))
	if !commitID.MatchString(merge) {
		return domain.LadoMergedCommits{}, errors.Errorf("read the commits after a merge: %q is not a commit id", mergeSHA)
	}
	exec, ok, err := s.deps.Store.LadoExecution(ctx, session)
	switch {
	case err != nil:
		return domain.LadoMergedCommits{}, errors.Errorf("read execution %s: %w", session, err)
	case !ok:
		return domain.LadoMergedCommits{}, errors.Errorf("execution %s not found", session)
	}
	target := cmp.Or(targetBranch, exec.PR.TargetBranch, exec.BaseBranch)
	if target == "" {
		return domain.LadoMergedCommits{}, errors.Errorf("read the commits after merge %s: no base branch", merge)
	}
	task, ok, err := s.deps.Tasks.LadoTask(ctx, exec.TaskID)
	switch {
	case err != nil:
		return domain.LadoMergedCommits{}, errors.Errorf("read task %s: %w", exec.TaskID, err)
	case !ok:
		return domain.LadoMergedCommits{}, errors.Errorf("task %s not found", exec.TaskID)
	}
	place, err := s.verifyRepo(ctx, task, session, cmp.Or(prURL, exec.PR.URL))
	if err != nil {
		return domain.LadoMergedCommits{}, err
	}
	remote := cmp.Or(exec.BaseRemote, "origin")
	if place.crossRepo {
		_, remote = s.resolveBase(ctx, place.dir, place.configured, false)
	}
	result := domain.LadoMergedCommits{BaseRef: remote + "/" + target}
	if result.TipSHA, err = s.deps.Git.RevParse(ctx, place.dir, "refs/remotes/"+result.BaseRef); err != nil {
		return domain.LadoMergedCommits{}, errors.Errorf("read the base %s: %w", result.BaseRef, err)
	}
	if result.TipAt, err = dated.CommitTime(ctx, place.dir, result.TipSHA); err != nil {
		return domain.LadoMergedCommits{}, err
	}
	onBase, err := s.deps.Git.IsAncestor(ctx, place.dir, merge, result.TipSHA)
	switch {
	case err != nil:
		return domain.LadoMergedCommits{}, err
	case !onBase:
		return domain.LadoMergedCommits{}, errors.Errorf("the merge commit %s is not on %s at %s", shortCommit(merge), result.BaseRef, shortCommit(result.TipSHA))
	}
	if result.Commits, err = dated.DatedCommits(ctx, place.dir, merge, result.TipSHA); err != nil {
		return domain.LadoMergedCommits{}, err
	}
	return result, nil
}
