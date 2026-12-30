package ladoqueue

import (
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

const migrationsLado = "backend/internal/storage/sqlite/migrations_lado"

// sharedFilesInput is a run input that holds 0023 on the LADO track and
// names the sqlc generated files.
func sharedFilesInput() ladotask.RunInput {
	in := mrRunInput(mrPlanText)
	in.Migrations = []domain.LadoMigrationReservation{{ID: "res-1", TaskID: "task-1", Track: migrationsLado, Number: 23, Width: 4}}
	in.GeneratedFiles = []domain.LadoGeneratedFiles{{Paths: []string{"backend/internal/storage/sqlite/gen/**"}, Command: "npm run sqlc"}}
	return in
}

// sharedFilesPrompts are every worker's prompt of the input, by role.
func sharedFilesPrompts(in ladotask.RunInput) map[string]string {
	task := domain.LadoTask{ID: "task-1", IssueRef: "github:acme/app#12", Repo: domain.TrackerRepo{Provider: domain.TrackerProviderGitHub, Native: "acme/app"}}
	part := domain.LadoTaskPart{PartID: "store", Title: "Store", Steps: []int{1}, AffectedPaths: []string{"backend/**"}, Branch: "b/store", MergeTipSHA: "abc"}
	run := domain.LadoPartRun{Branch: "b/root", HeadSHA: "def"}
	c := domain.LadoResolveCandidate{PRSourceBranch: "feature"}
	c.Execution.PR.URL = "https://github.com/acme/app/pull/3"
	c.Execution.PR.Mergeability = domain.MergeConflicting
	repo := resolveRepo{task: task, remote: "origin", baseBranch: "main"}
	return map[string]string{
		"single":      workerPrompt(task, in, "main", false, nil, verifySkills{}),
		"part":        partPrompt(task, in, part, []domain.LadoTaskPart{part}, "b/store", nil, false),
		"merge":       mergePrompt(task, in, part, "b/merge", "", part.MergeTipSHA),
		"integration": integrationPrompt(task, in, nil, run, []domain.LadoTaskPart{part}, nil, nil, verifySkills{}, nil),
		"resolve":     resolvePrompt(task, in, nil, c, repo, "lado/resolve", "abc", "def"),
	}
}

// #128: every worker hears the number LADO reserved for the task's new
// migration, after the plan, and what its role does with generated files.
func TestEveryWorkerPromptNamesTheReservedMigrationNumber(t *testing.T) {
	roleRule := map[string]string{
		"single":      "As your last step, right before you open the pull request, merge the latest base branch",
		"part":        "`git restore --staged --worktree -- backend/internal/storage/sqlite/gen` and `git clean -fd -- backend/internal/storage/sqlite/gen`",
		"integration": "The parts left them uncommitted. Right before you open the pull request, merge the latest base branch",
		"merge":       "When a generated file conflicts, do not merge it by hand",
		"resolve":     "When a generated file conflicts, do not merge it by hand",
	}
	for role, prompt := range sharedFilesPrompts(sharedFilesInput()) {
		wantAll(t, role, prompt, []string{
			"## Migration numbers LADO reserved",
			"- `" + migrationsLado + "/`: `0023_<name>.sql`\n",
			"use these and no other",
			"move it to the reserved number with `git mv` and fix the tests and code that name its old number",
			// #192: a question for the developer in every role, the resolve
			// worker's too, whose needs-input stays its needs_human path.
			"do not pick another one: run `ao report --needs-input --note \"LADO reserved <number> for <track> but the base has <its largest number>: which number should <track> use?\nRecommendation: <the number you would use, or none>\"` and wait.",
			"A track numbered by time (14 digits or more) gets no reservation",
			"## Generated files",
			"- `backend/internal/storage/sqlite/gen/**`: `npm run sqlc`\n",
			"instead of AGENTS.md's rule to commit them together with the change",
			roleRule[role],
		}, nil)
		if at, plan := strings.Index(prompt, "## Migration numbers LADO reserved"), strings.Index(prompt, mrPlanText); plan < 0 || at < plan {
			t.Errorf("%s: the shared files paragraph must follow the plan", role)
		}
	}
	// A part does not commit generated files; the others never hear that.
	for role, prompt := range sharedFilesPrompts(sharedFilesInput()) {
		if commits := strings.Contains(prompt, "but do not commit them"); commits != (role == "part") {
			t.Errorf("%s: tells to leave generated files uncommitted = %v", role, commits)
		}
	}
}

// A task that holds no number and changes no generated file gets neither
// section; one that holds numbers only gets no generated files section.
func TestSharedFilesParagraphSaysOnlyWhatTheTaskHas(t *testing.T) {
	for role, prompt := range sharedFilesPrompts(mrRunInput(mrPlanText)) {
		wantAll(t, role, prompt, nil, []string{"## Migration numbers LADO reserved", "## Generated files"})
	}
	in := sharedFilesInput()
	in.GeneratedFiles = nil
	for role, prompt := range sharedFilesPrompts(in) {
		wantAll(t, role, prompt, []string{"`0023_<name>.sql`"}, []string{"## Generated files"})
	}
}

// In a workspace the track is named under its repository's folder, and a
// wide timestamp number keeps its digits.
func TestSharedFilesParagraphNamesTheRepositoryOfATrack(t *testing.T) {
	in := mrRunInput(mrPlanText)
	in.Migrations = []domain.LadoMigrationReservation{
		{Repo: "back", Track: "db/migrations", Number: 7, Width: 3},
		{Track: migrationsLado, Number: 24, Width: 4},
	}
	got := sharedFilesParagraph(in, roleSingle)
	wantAll(t, "workspace", got, []string{"- `back/db/migrations/`: `007_<name>.sql`\n", "- `" + migrationsLado + "/`: `0024_<name>.sql`\n"}, nil)
}

// A glob that fixes no folder gets no pathspec: git clean must never run on
// the whole worktree.
func TestGeneratedPathspecsSkipAGlobWithoutAFolder(t *testing.T) {
	entries := []domain.LadoGeneratedFiles{
		{Paths: []string{"**/*.gen.go", "api/openapi.yaml", "gen/**"}, Command: "make gen"},
		{Paths: []string{"gen/**"}, Command: "make gen"},
	}
	if got, want := generatedPathspecs(entries), "api/openapi.yaml gen"; got != want {
		t.Fatalf("generatedPathspecs = %q, want %q", got, want)
	}
	only := []domain.LadoGeneratedFiles{{Paths: []string{"**/*.gen.go"}, Command: "make gen"}}
	in := mrRunInput(mrPlanText)
	in.GeneratedFiles = only
	got := sharedFilesParagraph(in, rolePart)
	wantAll(t, "part", got, []string{"put them back as they were"}, []string{"git clean"})
}
