package domain

// LADO fork: a project's skills, agents and instruction files that a LADO
// session's instructions list as the project's experts (#29,
// docs/LJY-PRD/HARNESS.md §9.4). service/ladosetup reads them from the
// project's repository and service/ladotask renders them for the session's
// role and tool, so the type lives here to keep the two apart.

// LadoProjectReference is one file a project's repository tracks that a
// session can use: a skill's SKILL.md, an agent file or an instruction file.
type LadoProjectReference struct {
	// Kind is LadoSetupKindSkill, LadoSetupKindAgent or
	// LadoSetupKindInstructions.
	Kind LadoSetupKind
	// Loader is the tool that reads the file by itself in a worktree:
	// LadoSetupToolClaudeCode or LadoSetupToolCodex.
	Loader LadoSetupTool
	// Path is relative to the repository root, with slashes. In a workspace
	// project it is relative to the session's working folder, the
	// workspace's root: a child repository's file starts with its folder
	// (back/.claude/skills/verify/SKILL.md) (#239).
	Path string
	// Name is the skill's or agent's name on one line; for an instruction
	// file it is Path.
	Name string
	// Description is the skill's or agent's description on one line, with
	// its when_to_use; "" when the file could not be read.
	Description string
	// Repo is the repository the file is in (#239): "" in a single
	// repository project, LadoSkillRepoRoot for a workspace's root folder
	// and the child repository's folder otherwise.
	Repo string
	// Untracked marks a file of the workspace's root folder that git does
	// not track, or a root that is no git repository: a worker's working
	// folder may not have it.
	Untracked bool
}

// LadoReferenceList is a project's references with the repositories they
// were read from (#239).
type LadoReferenceList struct {
	// Refs are sorted by Path.
	Refs []LadoProjectReference
	// Workspace marks a workspace project.
	Workspace bool
	// Repos are the workspace's registered child folders, sorted.
	Repos []string
	// Unread are the repositories LADO could not read, LadoSkillRepoRoot
	// among them when the root's git failed. A repository here may have
	// references the list does not hold.
	Unread []string
}
