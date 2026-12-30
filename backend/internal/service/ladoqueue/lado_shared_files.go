package ladoqueue

// The paragraph every LADO worker's prompt ends with about the files
// parallel work shares (#128, docs/LJY-PRD/TDD.md §5.3 and §5.4): the
// migration numbers LADO reserved for the task, and the generated files its
// plan may change with the command that makes them again. Both come from
// ladotask.RunInput, so the prompt functions keep their signatures: the
// dispatcher puts the numbers it just reserved there, and later workers read
// them from the store again, after verification renumbered a clash.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// sharedRole is what a worker does with the shared files.
type sharedRole int

const (
	// roleSingle is the one worker of a plan without parts.
	roleSingle sharedRole = iota
	// rolePart is a part's worker, which leaves generated files uncommitted.
	rolePart
	// roleIntegration is a parts run's integration worker.
	roleIntegration
	// roleMerge is the worker that merges a part that conflicted.
	roleMerge
	// roleResolve is the worker that takes a pull request's base in.
	roleResolve
)

// sharedFilesParagraph is the prompt's last section on the files parallel
// work shares: "" when the task holds no reservation and its plan names no
// generated file.
func sharedFilesParagraph(in ladotask.RunInput, role sharedRole) string {
	var b strings.Builder
	if len(in.Migrations) > 0 {
		b.WriteString(migrationsSection(in.Migrations, role))
	}
	if len(in.GeneratedFiles) > 0 {
		b.WriteString(generatedSection(in.GeneratedFiles, role))
	}
	return b.String()
}

// migrationsSection lists the task's reserved numbers and how to use them.
func migrationsSection(reservations []domain.LadoMigrationReservation, role sharedRole) string {
	var b strings.Builder
	b.WriteString("\n## Migration numbers LADO reserved\n\n")
	b.WriteString("LADO reserved these migration numbers for this task, one for each track the plan adds a migration to. " +
		"Other tasks running at the same time hold other numbers, so use these and no other:\n\n")
	for _, r := range reservations {
		fmt.Fprintf(&b, "- `%s/`: `%s`\n", reservationFolder(r), r.FileName("<name>"))
	}
	b.WriteString("\nName the task's new migration file on each track with its reserved number; a track gets one new file. ")
	switch role {
	case rolePart:
		b.WriteString("Only the part whose steps add the migration writes it. ")
	case roleMerge, roleResolve:
		b.WriteString("When both sides of the merge add a migration file on the track, the task's own file takes the reserved number. ")
	}
	b.WriteString("If the branch already has a new migration file on the track with another number, move it to the reserved number with `git mv` " +
		"and fix the tests and code that name its old number. ")
	b.WriteString("If the reserved number is not above every number the track already has in your worktree's base, do not pick another one: " +
		"run `ao report --needs-input --note \"LADO reserved <number> for <track> but the base has <its largest number>: which number should <track> use?\nRecommendation: <the number you would use, or none>\"` and wait. ")
	b.WriteString("A track numbered by time (14 digits or more) gets no reservation: add its migrations the way the repository's rules say.\n")
	return b.String()
}

// reservationFolder is the reservation's track folder as the worker finds
// it: in a workspace, under its repository's folder.
func reservationFolder(r domain.LadoMigrationReservation) string {
	track := strings.Trim(r.Track, "/")
	if repo := strings.Trim(r.Repo, "/"); repo != "" {
		return repo + "/" + track
	}
	return track
}

// generatedSection lists the generated files the plan may change, with
// their commands, and the role's rule for them.
func generatedSection(entries []domain.LadoGeneratedFiles, role sharedRole) string {
	var b strings.Builder
	b.WriteString("\n## Generated files\n\n")
	b.WriteString("The plan's paths may change these generated files. Each is made by its command, run from the repository root:\n\n")
	for _, entry := range entries {
		fmt.Fprintf(&b, "- %s: `%s`\n", pathList(entry.Paths), entry.Command)
	}
	b.WriteString("\nLADO workers follow this rule for generated files instead of AGENTS.md's rule to commit them together with the change that needs them, " +
		"so parallel work does not conflict on them:\n\n")
	switch role {
	case rolePart:
		b.WriteString("- Make them locally with their commands and use them to build and test, but do not commit them: " +
			"the integration worker makes them once on the merged result.\n")
		spec := generatedPathspecs(entries)
		if spec == "" {
			b.WriteString("- Before each commit, put them back as they were, and do not add a new generated file.\n")
			break
		}
		fmt.Fprintf(&b, "- Before each commit, put them back with `git restore --staged --worktree -- %s` and `git clean -fd -- %s`. "+
			"Do not add a new generated file; add your files by path, not with `git add -A`.\n", spec, spec)
	case roleIntegration:
		b.WriteString("- The parts left them uncommitted. Right before you open the pull request, merge the latest base branch into the integration branch, " +
			"run each command above and commit what it changed in a commit of its own.\n")
	case roleSingle:
		b.WriteString("- Make them as you need while you work. As your last step, right before you open the pull request, merge the latest base branch into your branch, " +
			"run each command above and commit what it changed in a commit of its own.\n")
	case roleMerge, roleResolve:
		b.WriteString("- When a generated file conflicts, do not merge it by hand: take one side (`git checkout --ours -- <file>` or `--theirs`), " +
			"finish the merge, then run its command and commit what it changed.\n")
	}
	return b.String()
}

// generatedPathspecs names the entries' paths for git: each glob's fixed
// leading folders, or the file a glob without a wildcard names, each once;
// "" when no glob fixes one.
func generatedPathspecs(entries []domain.LadoGeneratedFiles) string {
	var specs []string
	for _, glob := range domain.LadoGeneratedGlobs(entries) {
		var fixed []string
		for _, segment := range strings.Split(strings.Trim(glob, "/"), "/") {
			if strings.ContainsAny(segment, "*?[") {
				break
			}
			fixed = append(fixed, segment)
		}
		// A glob that fixes no folder would make git clean the whole
		// worktree; it gets no pathspec.
		spec := strings.Join(fixed, "/")
		if spec != "" && !slices.Contains(specs, spec) {
			specs = append(specs, spec)
		}
	}
	return strings.Join(specs, " ")
}
