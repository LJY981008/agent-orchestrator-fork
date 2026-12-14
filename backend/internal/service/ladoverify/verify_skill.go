package ladoverify

// LADO fork (#123): reading whether a tree holds the project's verify skill
// (domain.LadoVerifySkillPaths). The project view reads it at the base
// branch the dispatcher starts workers from; the evidence item reads it at
// the PR head. The tree is read with git ls-tree, never from a work tree,
// which may be at another branch.

import (
	"context"
	"slices"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// treePather tells which of some paths a commit's tree holds
// (ExecGit.TreePaths). It is not part of Git, so that the Git fakes of the
// tests need not have it: without it LADO cannot tell whether a tree holds
// the verify skill.
type treePather interface {
	TreePaths(ctx context.Context, dir, rev string, paths []string) ([]string, error)
}

var _ treePather = ExecGit{}

// TreePaths runs git ls-tree -z --name-only --full-tree on rev, limited to
// paths, and returns the ones the tree holds, in the order of paths. An
// empty rev, or one that starts with a dash, is refused without running
// git; no paths need no git either.
func (ExecGit) TreePaths(ctx context.Context, dir, rev string, paths []string) ([]string, error) {
	if rev == "" || strings.HasPrefix(rev, "-") {
		return nil, errors.Errorf("list the paths of %q: not a revision", rev)
	}
	if len(paths) == 0 {
		return nil, nil
	}
	args := append([]string{"ls-tree", "-z", "--name-only", "--full-tree", "--end-of-options", rev, "--"}, paths...)
	out, err := runGit(ctx, dir, gitTimeout, args...)
	if err != nil {
		return nil, errors.Errorf("list the paths of %s in %s: %w", rev, dir, err)
	}
	listed := splitPaths(out)
	var held []string
	for _, path := range paths {
		if slices.Contains(listed, path) && !slices.Contains(held, path) {
			held = append(held, path)
		}
	}
	return held, nil
}

// VerifySkillRead is whether one of a project's repositories holds the verify
// skill at its base branch. Repo is the repository's domain.LadoRepoRef, the
// value a LADO task's repository takes; Folder is its folder in a workspace,
// empty for a single-repository project. Path is the first of
// domain.LadoVerifySkillPaths the base branch's tree holds, empty for none.
// Err says why LADO could not tell; Path is empty then.
type VerifySkillRead struct {
	Repo   string
	Folder string
	Path   string
	Err    error
}

// ErrorMessage is why LADO could not read the repository's base branch, on
// one line without secrets; empty when it could.
func (r VerifySkillRead) ErrorMessage() string {
	if r.Err == nil {
		return ""
	}
	return redactedErrorLine(r.Err)
}

// ProjectVerifySkills reads, for each of the project's repositories LADO can
// make tasks in (projectRepos: an origin on a host LADO supports), whether
// its base branch holds the verify skill. The base branch is the dispatcher's:
// the canonical ref the branch resolver gives (BaseRef), else
// refs/remotes/<remote, origin when empty>/<branch>. Without a resolver the
// branch the project configures is read on origin. A project without such
// a repository has an empty list.
func (s *Service) ProjectVerifySkills(ctx context.Context, projectID domain.ProjectID) ([]VerifySkillRead, error) {
	places, err := s.projectRepos(ctx, projectID)
	if err != nil {
		return nil, err
	}
	tree, canList := s.deps.Git.(treePather)
	reads := make([]VerifySkillRead, 0, len(places))
	for _, place := range places {
		read := VerifySkillRead{Repo: domain.LadoRepoRef(place.repo), Folder: place.relative}
		read.Path, read.Err = s.verifySkillAtBase(ctx, place, tree, canList)
		reads = append(reads, read)
	}
	return reads, nil
}

// verifySkillAtBase returns the verify skill path the repository's base
// branch holds, empty for none.
func (s *Service) verifySkillAtBase(ctx context.Context, place repoPlace, tree treePather, canList bool) (string, error) {
	if !canList {
		return "", errors.New("the git LADO uses cannot list a tree's paths")
	}
	rev, err := s.baseRefOf(ctx, place)
	if err != nil {
		return "", err
	}
	held, err := tree.TreePaths(ctx, place.dir, rev, domain.LadoVerifySkillPaths())
	if err != nil {
		return "", err
	}
	if len(held) == 0 {
		return "", nil
	}
	return held[0], nil
}

// baseRefOf resolves the ref of a repository's base branch as the dispatcher
// does: the resolver's canonical BaseRef, else the remote-tracking ref of
// its remote and branch.
func (s *Service) baseRefOf(ctx context.Context, place repoPlace) (string, error) {
	if s.deps.Branches == nil {
		if place.configured == "" {
			return "", errors.New("the project names no base branch and no branch resolver is wired")
		}
		return "refs/remotes/origin/" + place.configured, nil
	}
	ctx, cancel := context.WithTimeout(ctx, baseResolveTimeout)
	defer cancel()
	base, err := s.deps.Branches.ResolveDefaultBranch(ctx, place.dir, place.configured)
	switch {
	case err != nil:
		return "", errors.Errorf("resolve the base branch: %w", err)
	case base.BaseRef != "":
		return base.BaseRef, nil
	case base.Branch == "":
		return "", errors.New("resolve the base branch: no branch")
	}
	remote := base.Remote
	if remote == "" {
		remote = "origin"
	}
	return "refs/remotes/" + remote + "/" + base.Branch, nil
}

// VerifySkills is ProjectVerifySkills for the project view: an unknown or
// archived project is PROJECT_NOT_FOUND. A repository LADO could not read
// is logged and keeps its error.
func (s *Service) VerifySkills(ctx context.Context, projectID domain.ProjectID) ([]VerifySkillRead, error) {
	project, ok, err := s.deps.Projects.GetProject(ctx, string(projectID))
	switch {
	case err != nil:
		s.deps.Log.Error("LADO could not read a project", "project", projectID, "err", err)
		return nil, apierr.Internal("PROJECT_LOAD_FAILED", "Failed to load project")
	case !ok || !project.ArchivedAt.IsZero():
		return nil, apierr.NotFound("PROJECT_NOT_FOUND", "Unknown project")
	}
	reads, err := s.ProjectVerifySkills(ctx, projectID)
	if err != nil {
		s.deps.Log.Error("LADO could not read the verify skills of a project", "project", projectID, "err", err)
		return nil, apierr.Internal("LADO_VERIFY_FAILED", "LADO could not read the verify skills of the project's repositories")
	}
	for _, read := range reads {
		if read.Err != nil {
			s.deps.Log.Warn("LADO could not read whether a base branch holds the verify skill", "project", projectID,
				"repo", read.Repo, "err", redactedErrorLine(read.Err))
		}
	}
	return reads, nil
}
