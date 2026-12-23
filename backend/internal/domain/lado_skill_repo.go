package domain

// LADO fork: the skills of a project with several repositories (#239). A
// workspace project's skills are read from its root folder and from each
// registered child repository, so a skill's name alone can be in more than
// one of them. A plan names a skill by its name when one repository has it
// and as "<repository>/<skill>" (back/verify) when more do; "./<skill>" is
// the root folder's.

import (
	"slices"
	"strings"
)

// LadoSkillRepoRoot is the repository value of a workspace's root folder.
const LadoSkillRepoRoot = "."

// LadoSkillList is a project's skills with the repositories they were read
// from, as LadoReferenceList is for every reference.
type LadoSkillList struct {
	// Refs are sorted by Path.
	Refs []LadoSkillRef
	// Workspace marks a workspace project.
	Workspace bool
	// Repos are the workspace's registered child folders, sorted.
	Repos []string
	// Unread are the repositories LADO could not read.
	Unread []string
}

// LadoSkillMatch is what a skill name a plan gives resolves to.
type LadoSkillMatch struct {
	// Refs are the skills the name names, both tools' copies.
	Refs []LadoSkillRef
	// Ambiguous marks a name that skills of two or more repositories have.
	Ambiguous bool
	// Unsure marks a name no skill has that may be a skill of a repository
	// LADO could not read. It is not an unknown name.
	Unsure bool
}

// LadoSkillDisplayName is how a skill of repo is named: the name alone in a
// single repository project (repo ""), "./<name>" for the root folder and
// "<repo>/<name>" otherwise.
func LadoSkillDisplayName(repo, name string) string {
	switch repo {
	case "":
		return name
	case LadoSkillRepoRoot:
		return "./" + name
	}
	return repo + "/" + name
}

// LadoPathRepo finds the registered child folder a path relative to the
// workspace's root lies in: the longest folder of repos the path is or
// starts with followed by "/", compared exactly. rest is the path inside
// it. ok is false, with the path as rest, for a path in no child, such as a
// root folder's file. A leading "./" is not part of the path.
func LadoPathRepo(path string, repos []string) (repo, rest string, ok bool) {
	path = strings.TrimPrefix(path, "./")
	for _, r := range repos {
		r = strings.Trim(r, "/")
		if r == "" || r == LadoSkillRepoRoot || len(r) <= len(repo) {
			continue
		}
		if path == r {
			repo, rest, ok = r, "", true
		} else if strings.HasPrefix(path, r+"/") {
			repo, rest, ok = r, path[len(r)+1:], true
		}
	}
	if !ok {
		return "", path, false
	}
	return repo, rest, true
}

// LadoResolveSkill finds the skills name names in list. A name that starts
// with a registered child folder and "/" names a skill of that folder, the
// longest such folder, and "./" one of the root folder; such a prefix is
// read in a workspace project only. Any other name is looked up in every
// repository, and skills of two or more repositories make it Ambiguous; the
// copies of one repository's .claude and .agents folders do not. A name no
// skill has is Unsure when its repository, or for a name without a prefix
// any repository, is one LADO could not read.
func LadoResolveSkill(name string, list LadoSkillList) LadoSkillMatch {
	repo, bare, scoped := "", name, false
	if list.Workspace {
		if rest, ok := strings.CutPrefix(name, "./"); ok {
			repo, bare, scoped = LadoSkillRepoRoot, rest, true
		} else if r, rest, ok := LadoPathRepo(name, list.Repos); ok && rest != "" {
			repo, bare, scoped = r, rest, true
		}
	}
	var match LadoSkillMatch
	var repos []string
	for _, ref := range LadoFindSkills(bare, list.Refs) {
		if scoped && ref.Repo != repo {
			continue
		}
		match.Refs = append(match.Refs, ref)
		if !slices.Contains(repos, ref.Repo) {
			repos = append(repos, ref.Repo)
		}
	}
	match.Ambiguous = len(repos) > 1
	if len(match.Refs) == 0 {
		if scoped {
			match.Unsure = slices.Contains(list.Unread, repo)
		} else {
			match.Unsure = len(list.Unread) > 0
		}
	}
	return match
}

// LadoCheckSkillNames returns the names the plan's steps mark that no skill
// of list has (unknown) and the ones skills of more than one repository have
// (ambiguous), in step order and each once. A name that may be a skill of a
// repository LADO could not read is in neither.
func LadoCheckSkillNames(plan LadoPlan, list LadoSkillList) (unknown, ambiguous []string) {
	for _, name := range LadoPlanSkills(plan, LadoRoleSingle, "") {
		match := LadoResolveSkill(name, list)
		switch {
		case match.Ambiguous:
			ambiguous = append(ambiguous, name)
		case len(match.Refs) == 0 && !match.Unsure:
			unknown = append(unknown, name)
		}
	}
	return unknown, ambiguous
}
