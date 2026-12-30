package ladoqueue

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopolicy"
)

// The worker learns what LADO verifies on its pull request and how to write
// the evidence file (decision k of the step 8 plan), after the approved plan,
// which stays as it was pinned.
func TestWorkerPromptAsksForEvidence(t *testing.T) {
	common := []string{
		"LADO verifies your pull request's head",
		"The CI checks its base branch requires must pass",
		"A changed path outside the plan's affected_paths needs the developer's confirmation",
		"When a check fails, you get a message: push a fix, and LADO checks the new head.",
		"Before you run `ao report --done`, write `lado/evidence.md` in your session artifact directory",
		"\nhead: <the full SHA of the commit this evidence describes>\n",
		"\ncriteria:\n  - criterion: 1 ",
		"      - check: <a CI check name on the pull request>\n",
		"      - command: <a LADO check command name>\n",
		"      - commit: <a commit SHA in this branch>\n",
	}
	for _, c := range []struct {
		name       string
		checks     []domain.LadoCheckCommand
		validators []ladopolicy.ValidatorKind
		// observed are validators the snapshot pins as observe (#124).
		observed []ladopolicy.ValidatorKind
		want     []string
		absent   []string
	}{
		{
			name:   "the project's commands and the rules' validators",
			checks: []domain.LadoCheckCommand{{Name: "lint", Command: "npm run lint"}, {Name: "unit tests", Command: "go test ./..."}},
			validators: []ladopolicy.ValidatorKind{
				ladopolicy.ValidatorChecksMustPass, ladopolicy.ValidatorProtectedPaths, ladopolicy.ValidatorCommitMessageLocale,
			},
			want: []string{
				"The project's check commands `lint` and `unit tests` must pass; LADO runs them in this worktree",
				"Your commit messages and the pull request title must follow the commit message rule.",
				"a changed protected path fails unless the plan names it.",
			},
			absent: []string{"npm run lint", "go test"},
		},
		{
			name:   "one command",
			checks: []domain.LadoCheckCommand{{Name: "check", Command: "make check"}},
			want:   []string{"The project's check command `check` must pass; LADO runs it in this worktree"},
		},
		{
			name:       "an observe commit message validator (#124)",
			validators: []ladopolicy.ValidatorKind{ladopolicy.ValidatorProtectedPaths},
			observed:   []ladopolicy.ValidatorKind{ladopolicy.ValidatorCommitMessageLocale},
			want:       []string{"a changed protected path fails unless the plan names it."},
			absent:     []string{"commit message rule"},
		},
		{
			name:   "no commands and a snapshot without validators",
			absent: []string{"check command `", "check commands `", "commit message rule", "protected path"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.store.checks = c.checks
			f.tasks.input.Snapshot = snapshotWithValidators(t, c.validators...)
			if len(c.observed) > 0 {
				f.tasks.input.Snapshot = snapshotWithObserved(t, f.tasks.input.Snapshot, c.observed...)
			}
			f.store.add(testEntry("entry-1", t0.Add(-10*time.Minute)))

			f.tick(t, t0)

			spawned := f.sessions.spawned()
			if len(spawned) != 1 {
				t.Fatalf("spawned %d workers, want 1", len(spawned))
			}
			prompt := spawned[0].Prompt
			plan := "## Approved plan (revision 2, sha256 a1b2c3d4e5f6)\n\n" + testPlanText + "\n## Verification and evidence\n\n"
			if !strings.Contains(prompt, plan) {
				t.Fatalf("prompt does not hold the approved plan unchanged before the verification section:\n%s", prompt)
			}
			for _, want := range append(common, c.want...) {
				if !strings.Contains(prompt, want) {
					t.Errorf("prompt lacks %q:\n%s", want, prompt)
				}
			}
			for _, absent := range c.absent {
				if strings.Contains(prompt, absent) {
					t.Errorf("prompt holds %q:\n%s", absent, prompt)
				}
			}
		})
	}
}

// snapshotWithObserved is snapshot with observe validators of the given
// kinds added (#124).
func snapshotWithObserved(t *testing.T, snapshot domain.LadoPolicySnapshot, kinds ...ladopolicy.ValidatorKind) domain.LadoPolicySnapshot {
	t.Helper()
	var content ladopolicy.SnapshotContent
	if err := json.Unmarshal(snapshot.Content, &content); err != nil {
		t.Fatalf("decode the snapshot: %v", err)
	}
	for _, kind := range kinds {
		content.Validators = append(content.Validators, ladopolicy.SnapshotValidator{Kind: kind, Config: json.RawMessage("{}"), Operation: domain.LadoRuleObserve})
	}
	data, err := json.Marshal(content)
	if err != nil {
		t.Fatalf("encode the snapshot: %v", err)
	}
	snapshot.Content = data
	return snapshot
}

// snapshotWithValidators is the fixture's snapshot with the validators of
// the given kinds.
func snapshotWithValidators(t *testing.T, kinds ...ladopolicy.ValidatorKind) domain.LadoPolicySnapshot {
	t.Helper()
	snapshot := testSnapshot(claudeAgent(), false)
	var content ladopolicy.SnapshotContent
	if err := json.Unmarshal(snapshot.Content, &content); err != nil {
		t.Fatalf("decode the fixture's snapshot: %v", err)
	}
	for _, kind := range kinds {
		content.Validators = append(content.Validators, ladopolicy.SnapshotValidator{Kind: kind, Config: json.RawMessage("{}")})
	}
	data, err := json.Marshal(content)
	if err != nil {
		t.Fatalf("encode the snapshot: %v", err)
	}
	snapshot.Content = data
	return snapshot
}

// executionPromptMaxBytes is each execution worker's prompt on the fixed
// input of executionPrompts, measured before #278 changed any wording. It is
// never raised: new wording takes the same bytes out elsewhere.
var executionPromptMaxBytes = map[string]int{
	"single":      9777,
	"part":        5886,
	"integration": 12226,
}

// executionPrompts are the single, part and integration workers' prompts on
// one fixed input; the integration worker has one new knowledge note to fold.
func executionPrompts() map[string]string {
	prompts := sharedFilesPrompts(sharedFilesInput())
	task := domain.LadoTask{ID: "task-1", IssueRef: "github:acme/app#12", Repo: domain.TrackerRepo{Provider: domain.TrackerProviderGitHub, Native: "acme/app"}}
	part := domain.LadoTaskPart{PartID: "store", Title: "Store", Steps: []int{1}, AffectedPaths: []string{"backend/**"}, Branch: "b/store", MergeTipSHA: "abc"}
	run := domain.LadoPartRun{Branch: "b/root", HeadSHA: "def"}
	notes := []domain.LadoKnowledgeEntry{{Slug: "store-map", Title: "Where the store lives", Revision: 1}}
	prompts["integration"] = integrationPrompt(task, sharedFilesInput(), nil, run, []domain.LadoTaskPart{part}, nil, notes, verifySkills{}, nil)
	return map[string]string{"single": prompts["single"], "part": prompts["part"], "integration": prompts["integration"]}
}

// #278: no execution worker's prompt grows past the bytes it had before the
// record places wording came in.
func TestExecutionPromptsStayWithinMeasuredBytes(t *testing.T) {
	prompts := executionPrompts()
	for role, limit := range executionPromptMaxBytes {
		got := len(prompts[role])
		t.Logf("%s: %d bytes (limit %d)", role, got, limit)
		if got == 0 || got > limit {
			t.Errorf("%s: %d bytes, want 1 to %d", role, got, limit)
		}
	}
}
