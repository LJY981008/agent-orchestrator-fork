package ladoskill

// LADO fork: the repositories of a workspace project's skills (#239). A
// workspace's skills come from its root folder and each registered child, so
// a name the plan or a report gives is resolved in the project's skill list
// (domain.LadoResolveSkill) before it is read for, shown or stored: a name
// one repository has is that repository's, and a name several have stays
// unplaced. A single-repository project has no repositories and every
// helper here leaves its names as they are.

import (
	"slices"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// resolvedName is a skill name resolved in a project's skill list.
type resolvedName struct {
	// key is the name a read record stores: the name as written, or in a
	// workspace "<repository>/<skill>" (domain.LadoSkillDisplayName) when
	// the name resolves to one repository.
	key string
	// repo is the repository the name names: the one its prefix gives, or
	// the only one that has a skill of the name. "" when there is none, or
	// more than one, and always in a single-repository project.
	repo string
	// bare is the name without its repository prefix.
	bare  string
	match domain.LadoSkillMatch
}

// resolveName resolves name in list.
func resolveName(name string, list domain.LadoSkillList) resolvedName {
	out := resolvedName{key: name, bare: name, match: domain.LadoResolveSkill(name, list)}
	if !list.Workspace {
		return out
	}
	if repo, bare, ok := scopedName(name, list.Repos); ok {
		out.repo, out.bare = repo, bare
		out.key = domain.LadoSkillDisplayName(repo, bare)
		return out
	}
	if repos := refRepos(out.match.Refs); len(repos) == 1 {
		out.repo = repos[0]
		out.key = domain.LadoSkillDisplayName(out.repo, name)
	}
	return out
}

// scopedName splits a workspace skill name that starts with "./" or a
// registered child's folder and "/" into that repository and the name
// inside it, as domain.LadoResolveSkill reads the prefix.
func scopedName(name string, repos []string) (repo, bare string, ok bool) {
	if rest, found := strings.CutPrefix(name, "./"); found && rest != "" {
		return domain.LadoSkillRepoRoot, rest, true
	}
	if r, rest, found := domain.LadoPathRepo(name, repos); found && rest != "" {
		return r, rest, true
	}
	return "", name, false
}

// refRepos is the distinct repositories of refs, in their order.
func refRepos(refs []domain.LadoSkillRef) []string {
	var out []string
	for _, ref := range refs {
		if !slices.Contains(out, ref.Repo) {
			out = append(out, ref.Repo)
		}
	}
	return out
}

// paths is the SKILL.md paths of the name's skills.
func (n resolvedName) paths() []string {
	paths := make([]string, 0, len(n.match.Refs))
	for _, ref := range n.match.Refs {
		paths = append(paths, ref.Path)
	}
	return paths
}

// rivals is the SKILL.md paths of the skills of the same name in the other
// repositories of the workspace (ladoskillscan.Target.Rivals). A name that
// is in no one repository has all of them, its own included: a read the
// scanner cannot tie to one path is then ambiguous. None in a single
// repository.
func (n resolvedName) rivals(list domain.LadoSkillList) []string {
	if !list.Workspace {
		return nil
	}
	var out []string
	for _, ref := range domain.LadoFindSkills(n.bare, list.Refs) {
		if n.repo != "" && ref.Repo == n.repo {
			continue
		}
		if !slices.Contains(out, ref.Path) {
			out = append(out, ref.Path)
		}
	}
	return out
}

// pathRepo is the repository of a SKILL.md path of a workspace's list: the
// registered child it lies in, or the root folder.
func pathRepo(path string, repos []string) string {
	if repo, _, ok := domain.LadoPathRepo(path, repos); ok {
		return repo
	}
	return domain.LadoSkillRepoRoot
}

// knownRepo reports whether repo is one of the workspace's: the root folder
// or a registered child, compared exactly.
func knownRepo(repo string, list domain.LadoSkillList) bool {
	return repo == domain.LadoSkillRepoRoot || slices.Contains(list.Repos, repo)
}

// sessionRepos is the registered repositories a session worked in, most
// certain first: the repositories of its tracked PRs, then the ones the run
// expects PRs in, then the one a single worker's paths lie in
// (LadoExecution.GuessedPRRepo, #245), then its part's
// (domain.LadoPartRepos), then its plan's. The first source that names any
// is used. Repositories the workspace does not register are left out. Only
// placing a report reads the guess; it decides nothing of the run.
func sessionRepos(plan domain.LadoPlan, exec domain.LadoExecution, list domain.LadoSkillList) []string {
	keep := func(repos []string) []string {
		var out []string
		for _, repo := range repos {
			repo = strings.Trim(repo, "/")
			if knownRepo(repo, list) && !slices.Contains(out, repo) {
				out = append(out, repo)
			}
		}
		return out
	}
	prs := exec.TrackedPRs()
	tracked := make([]string, 0, len(prs))
	for _, pr := range prs {
		tracked = append(tracked, pr.Repo)
	}
	if repos := keep(tracked); len(repos) > 0 {
		return repos
	}
	if repos := keep(exec.PRRepos); len(repos) > 0 {
		return repos
	}
	if repos := keep([]string{exec.GuessedPRRepo}); len(repos) > 0 {
		return repos
	}
	if exec.PartID != "" {
		for _, part := range plan.Parts {
			if part.ID == exec.PartID {
				if repos := keep(domain.LadoPartRepos(part, list.Repos)); len(repos) > 0 {
					return repos
				}
				break
			}
		}
	}
	return keep(plan.Repos)
}

// reportRepo is the repository a report's skill entry is stored under in a
// workspace: the repository it wrote when the workspace has it; else the
// prefix of the name, which is then dropped from it; else the only
// repository with a skill of the name; else the session's repository when
// it worked in only one (only gives it, "" otherwise), which also places a
// name several repositories have. "" when none of them tells.
func reportRepo(written, name string, list domain.LadoSkillList, only func() string) (repo, skill string) {
	if written != "" && knownRepo(written, list) {
		if r, bare, ok := scopedName(name, list.Repos); ok && r == written {
			return written, bare
		}
		return written, name
	}
	n := resolveName(name, list)
	if n.repo != "" {
		return n.repo, n.bare
	}
	return only(), name
}
