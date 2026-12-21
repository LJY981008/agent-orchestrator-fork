package ladoqueue

// LADO fork (#123): whether the tree a worker starts from holds the
// project's verify skill (domain.LadoVerifySkillPaths), and what the
// worker's prompt asks of it. The tree is read with git ls-tree at the
// commit the worker starts from, never from a work tree, which may be at
// another branch.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// treePather tells which of some paths a commit's tree holds
// (execGit.TreePaths). It is not part of Git, so that the Git fakes of the
// tests need not have it: without it LADO cannot tell whether a tree holds
// the verify skill.
type treePather interface {
	TreePaths(ctx context.Context, dir, rev string, paths []string) ([]string, error)
}

var _ treePather = execGit{}

// TreePaths runs git ls-tree -z --name-only --full-tree on rev, limited to
// paths, and returns the ones the tree holds, in the order of paths. An
// empty rev, or one that starts with a dash, is refused without running
// git; no paths need no git either. It is ladoverify.ExecGit.TreePaths.
func (execGit) TreePaths(ctx context.Context, dir, rev string, paths []string) ([]string, error) {
	if rev == "" || strings.HasPrefix(rev, "-") {
		return nil, errors.Errorf("list the paths of %q: not a revision", rev)
	}
	if len(paths) == 0 {
		return nil, nil
	}
	args := append([]string{"ls-tree", "-z", "--name-only", "--full-tree", "--end-of-options", rev, "--"}, paths...)
	out, err := runGit(ctx, dir, args...)
	if err != nil {
		return nil, errors.Errorf("list the paths of %s in %s: %w", rev, dir, err)
	}
	listed := strings.Split(out, "\x00")
	var held []string
	for _, path := range paths {
		if slices.Contains(listed, path) && !slices.Contains(held, path) {
			held = append(held, path)
		}
	}
	return held, nil
}

// verifySkills is what LADO read of the verify skill in the trees a worker
// starts from. known says LADO could read every tree; paths are the verify
// skills they hold, each the first of domain.LadoVerifySkillPaths a tree
// holds, prefixed with its repository's folder in a workspace. browserOff
// says the worker's role has no browser (verifyBrowserOff); the zero value
// keeps the browser sentence.
type verifySkills struct {
	known      bool
	paths      []string
	browserOff bool
}

// singleVerifySkills reads the verify skill of a single worker's tree: the
// commit sha (the dispatch's base) of the repository at dir. A worker of a
// workspace (#64) works from the workspace's root, in any of its
// repositories, so LADO does not tell it: the issue's repository alone could
// miss another's skill, and its paths would need the folder.
func (s *Service) singleVerifySkills(ctx context.Context, dir, sha string, workspace bool) verifySkills {
	if workspace {
		return verifySkills{}
	}
	path, ok := s.verifySkillAt(ctx, dir, sha)
	if !ok {
		return verifySkills{}
	}
	skills := verifySkills{known: true}
	if path != "" {
		skills.paths = []string{path}
	}
	return skills
}

// integrationVerifySkills reads the verify skill of each of a parts run's
// repositories at its base commit, naming a workspace repository's skill
// under its folder. A repository LADO cannot read leaves the whole unknown.
func (s *Service) integrationVerifySkills(ctx context.Context, repos []domain.LadoPartRunRepo) verifySkills {
	if len(repos) == 0 {
		return verifySkills{}
	}
	skills := verifySkills{known: true}
	for _, repo := range repos {
		path, ok := s.verifySkillAt(ctx, repo.Dir, repo.BaseSHA)
		if !ok {
			return verifySkills{}
		}
		if path == "" {
			continue
		}
		if folder := strings.Trim(repo.Relative, "/"); folder != "" {
			path = folder + "/" + path
		}
		skills.paths = append(skills.paths, path)
	}
	return skills
}

// verifyBrowserOff says the project turned the isolated browser off for the
// workers of role (#193), so their verify paragraph must not point at it.
// Settings LADO cannot read count as off: the worker's own launch would find
// no browser either.
func (s *Service) verifyBrowserOff(ctx context.Context, projectID domain.ProjectID, role string) bool {
	settings, err := s.deps.Store.LadoProjectSettings(ctx, projectID)
	if err != nil {
		s.deps.Log.Warn("LADO could not read a project's browser roles; it leaves the browser out of a worker's verify paragraph",
			"project", projectID, "role", role, "err", err)
		return true
	}
	return !settings.BrowserRoles.Allows(role)
}

// verifySkillAt returns the first verify skill path the commit sha of the
// repository at dir holds, "" for none, and whether LADO could tell. An
// empty sha runs no git.
func (s *Service) verifySkillAt(ctx context.Context, dir, sha string) (string, bool) {
	tree, ok := s.deps.Git.(treePather)
	if !ok || sha == "" {
		return "", false
	}
	held, err := tree.TreePaths(ctx, dir, sha, domain.LadoVerifySkillPaths())
	if err != nil {
		s.deps.Log.Warn("LADO could not read whether a worker's base holds the verify skill", "dir", dir, "rev", sha,
			"problem", problem(err, "git could not list the tree"))
		return "", false
	}
	if len(held) == 0 {
		return "", true
	}
	return held[0], true
}

// verifySkillParagraph asks the worker to run the project's verify skill
// before its pull request, or to say why it ran nothing, and to record what
// it did in the evidence file's run section and its done report (#123).
// LADO shows that record to the developer as information only.
func verifySkillParagraph(skills verifySkills) string {
	known := codeList(domain.LadoVerifySkillPaths())
	run := "run it once on the last head before you open or update the pull request: in Claude Code, invoke the verify skill " +
		"(Claude Code 2.1.286 and later also runs it on its own before a commit); in another agent, read that SKILL.md and follow it. " +
		"Put the screenshots and logs it makes in `" + verifyArtifactDir + "` in your session artifact directory and register each with `ao artifact add <path>`, " +
		"so the developer can open them in your session's Artifacts tab. "
	statuses := "write `status: done` when you launched the app and checked your change in it yourself, " +
		"`status: not_applicable` with a `reason` when you changed only documents or tests, and `status: none` otherwise. "
	var b strings.Builder
	switch {
	case skills.known && len(skills.paths) > 0:
		noun := "a verify skill at"
		if len(skills.paths) > 1 {
			noun = "verify skills at"
		}
		fmt.Fprintf(&b, "The commit you start from keeps %s %s, which says how to launch the app, drive it and check a change in it: %s", noun, codeList(skills.paths), run)
		b.WriteString("In the evidence file's `run:` section write `status: done`, the skill's path, the steps you took, the result and the paths of the attachments, " +
			"or, when you could not run it, `status: none` with a `reason`. ")
	case skills.known:
		fmt.Fprintf(&b, "The commit you start from keeps no verify skill (none of %s). In the evidence file's `run:` section %s", known, statuses)
		b.WriteString("Add the steps you took and the result when you ran it. Do not write a verify skill unless the plan asks for one. ")
	default:
		fmt.Fprintf(&b, "If the worktree of a repository you change holds one of %s, the project's verify skill, %s", known, run)
		fmt.Fprintf(&b, "Without one, do not write a verify skill unless the plan asks for one. In the evidence file's `run:` section %s", statuses)
		b.WriteString("Add the skill you ran, the steps you took, the result and the paths of the attachments when you ran it. ")
	}
	if !skills.browserOff {
		b.WriteString(verifyBrowserSentence)
	}
	b.WriteString("Write every attachment first and the evidence file last. ")
	b.WriteString("LADO records the run section on the head and shows it to the developer for information; it does not hold the integration. " +
		"End the note of `ao report --done` with `verify: <status> — <the result in one line>`.")
	return b.String()
}

// verifyBrowserSentence points the worker at its own isolated browser for
// the pages it checks (#189) and keeps the screenshots it takes with the
// rest of the verify run's attachments. A role whose browser is off (#193)
// does not get it.
const verifyBrowserSentence = "To open and check pages, use `ao lado browser`, your session's own isolated browser: " +
	"save each screenshot with `--filename` set to an absolute path under `" + verifyArtifactDir + "` in your session artifact directory, " +
	"then register it with `ao artifact add <path>`. "

// verifyArtifactDir is where in the session artifact directory a worker puts
// what its verify run made.
const verifyArtifactDir = "lado/verify/"
