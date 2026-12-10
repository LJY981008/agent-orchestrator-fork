package ladoverify

// LADO fork, #136: the commit_messages item of an upstream sync PR. A
// project may name its upstream, the repository it was forked from
// (domain.LadoUpstreamSync). The commits the upstream ref reaches are the
// upstream's, written in its language: the item leaves them out and judges
// the fork's own commits, and the subject of each merge commit that merges
// the upstream. It does so only while the remote still has the URL the
// setting pinned, in a repository that is no workspace child, and with the
// ref pinned to one commit, which the details name. A PR without a merge
// commit that the upstream did not touch keeps its details byte for byte.

import (
	"context"
	"slices"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// upstreamInput is what the project's upstream says for a head (#136). on
// says the setting applies to the repository verified; sha is the upstream
// ref's commit when it could be pinned, else errCode says why
// (domain.LadoUpstreamError*). err is a failed read of the setting, which
// makes the item wait.
type upstreamInput struct {
	on       bool
	ref, sha string
	errCode  string
	err      error
}

// resolveUpstream reads the project's upstream setting and pins its ref for
// the head (#136): only with the Korean commit message rule on and in a
// repository that is no workspace child. A remote whose URL is not the one
// the setting pinned leaves nothing out. With fetch, the upstream branch is
// fetched as the base branch is (fetchBase): at most every baseFetchEvery
// unless force, a failure logged and the last fetch used. A ref that cannot
// be read leaves nothing out.
func (s *Service) resolveUpstream(ctx context.Context, in *headInputs, fetch, force bool) {
	if in.validators.commitLocale == nil || in.prefix != "" {
		return
	}
	setting, err := s.deps.Store.LadoUpstreamSync(ctx, in.task.ProjectID)
	if err != nil {
		in.upstream = upstreamInput{on: true, err: err}
		return
	}
	if !setting.Enabled() {
		return
	}
	up := upstreamInput{on: true, ref: setting.Ref()}
	defer func() { in.upstream = up }()
	url, err := s.deps.Git.RemoteURL(ctx, in.dir, setting.Remote)
	if err != nil || !domain.LadoUpstreamSameURL(url, setting.RemoteURL) {
		up.errCode = domain.LadoUpstreamErrorRemoteChanged
		return
	}
	if fetch && s.fetchDue(fetchKey(in.dir, setting.Remote, setting.Branch), force) {
		if err := s.fetchBranch(ctx, in.dir, setting.Remote, setting.Branch); err != nil {
			s.deps.Log.Warn("LADO could not fetch the upstream branch; it uses the last fetch", "session", in.exec.SessionID,
				"remote", setting.Remote, "branch", setting.Branch, "err", redactedErrorLine(err))
		}
	}
	sha, err := s.deps.Git.RevParse(ctx, in.dir, up.ref)
	if err != nil {
		up.errCode = domain.LadoUpstreamErrorRefMissing
		return
	}
	up.sha = sha
}

// commitMessagesItem computes the commit_messages item of the head (#136).
func (s *Service) commitMessagesItem(ctx context.Context, in headInputs, branch branchFacts) (domain.LadoVerifyItem, error) {
	cfg := in.validators.commitLocale
	if cfg == nil {
		return EvaluateCommits(nil, nil, "")
	}
	if branch.err != nil {
		return domain.LadoVerifyItem{}, branch.err
	}
	up := in.upstream
	switch {
	case !up.on:
		return EvaluateCommits(cfg, branch.commits, in.exec.PR.Title)
	case up.err != nil:
		return domain.LadoVerifyItem{}, up.err
	case up.errCode != "":
		// Nothing is left out. Only a PR with a merge commit, a sync PR
		// candidate, says why; any other keeps its details.
		listed, err := s.deps.Git.CommitsExcluding(ctx, in.dir, branch.base, in.head, branch.base)
		if err != nil {
			return domain.LadoVerifyItem{}, err
		}
		if !slices.ContainsFunc(listed, isMerge) {
			return EvaluateCommits(cfg, branch.commits, in.exec.PR.Title)
		}
		return evaluateCommits(cfg, branch.commits, nil, in.exec.PR.Title,
			&domain.LadoCommitUpstream{Ref: up.ref, Error: up.errCode})
	}
	listed, err := s.deps.Git.CommitsExcluding(ctx, in.dir, branch.base, in.head, up.sha)
	if err != nil {
		return domain.LadoVerifyItem{}, err
	}
	var judged []Commit
	merges := map[string]bool{}
	own := 0
	for _, commit := range listed {
		if !isMerge(commit) {
			judged = append(judged, commit)
			own++
			continue
		}
		upstreamMerge, err := s.mergesUpstream(ctx, in.dir, commit, up.sha)
		if err != nil {
			return domain.LadoVerifyItem{}, err
		}
		// Another merge, as the worker's merge of the base, is left out as
		// before.
		if upstreamMerge {
			judged = append(judged, commit)
			merges[commit.SHA] = true
		}
	}
	excluded := max(len(branch.commits)-own, 0)
	if excluded == 0 && len(merges) == 0 {
		return EvaluateCommits(cfg, branch.commits, in.exec.PR.Title)
	}
	return evaluateCommits(cfg, judged, merges, in.exec.PR.Title,
		&domain.LadoCommitUpstream{Sync: true, Ref: up.ref, SHA: up.sha, Excluded: excluded})
}

// mergesUpstream reports whether a merge commit merges the upstream: a
// parent other than its first is one the pinned upstream commit reaches.
func (s *Service) mergesUpstream(ctx context.Context, dir string, commit Commit, upstream string) (bool, error) {
	var errs []error
	for _, parent := range commit.Parents[1:] {
		reached, err := s.deps.Git.IsAncestor(ctx, dir, parent, upstream)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if reached {
			return true, nil
		}
	}
	return false, errors.Join(errs...)
}

// isMerge reports whether a commit has more than one parent.
func isMerge(commit Commit) bool { return len(commit.Parents) > 1 }
