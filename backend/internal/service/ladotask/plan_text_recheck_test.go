package ladotask

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// recheckPlan is a parts plan: part a takes steps 1 and 2, part b step 3,
// and steps 4 and 5 are left to the integration worker.
const recheckPlan = `---
task: lado-task-1
issue: github:o/r#7
base_ref: main
steps:
  - Add the store method
  - Test the store method
  - Build the screen
  - Wire the daemon
  - Write the documents
acceptance_criteria:
  - It works
affected_paths:
  - back/a/**
  - front/**
  - docs/**
test_commands: []
risk: low
permission_ceiling: auto
review:
  required: false
plan_source: issue
parts:
  - id: a
    title: store
    steps: [1, 2]
    affected_paths:
      - back/a/**
    depends_on: []
  - id: b
    title: screen
    steps: [3]
    affected_paths:
      - front/**
    depends_on: []
---

Plan.
`

// fakeRunPlanStore answers RunPlans' reads: the session's linked execution,
// the revision and the entry's protected paths.
type fakeRunPlanStore struct {
	rev          domain.LadoPlanRevision
	protected    []string
	protectedErr error
}

func (f *fakeRunPlanStore) LadoExecution(_ context.Context, id domain.SessionID) (domain.LadoExecution, bool, error) {
	return domain.LadoExecution{SessionID: id, PlanRevisionID: f.rev.ID}, true, nil
}

func (f *fakeRunPlanStore) ListLadoTasks(context.Context, domain.ProjectID, bool) ([]domain.LadoTask, error) {
	return nil, nil
}

func (f *fakeRunPlanStore) LadoPlanRevision(_ context.Context, id domain.LadoPlanRevisionID) (domain.LadoPlanRevision, bool, error) {
	return f.rev, id == f.rev.ID, nil
}

func (f *fakeRunPlanStore) LadoEntryProtectedPaths(context.Context, string) ([]string, error) {
	return f.protected, f.protectedErr
}

type fakeRecheckBlobs map[string][]byte

func (f fakeRecheckBlobs) Put([]byte) (string, error) { return "", errors.New("read-only") }

func (f fakeRecheckBlobs) Get(sum string, _ int64) ([]byte, error) {
	data, ok := f[sum]
	if !ok {
		return nil, os.ErrNotExist
	}
	return data, nil
}

// recheckFixture is a prompt source with Plans over plan, a plan.md for its
// revision, and a session per id in sessions.
type recheckFixture struct {
	store    languageStore
	runs     *fakeRunPlanStore
	blobs    fakeRecheckBlobs
	dataDir  string
	planFile string
	lang     *fakeLanguage
}

func newRecheckFixture(t *testing.T, harness domain.AgentHarness, plan string) *recheckFixture {
	t.Helper()
	f := &recheckFixture{
		store:   newLanguageStore(harness),
		runs:    &fakeRunPlanStore{rev: domain.LadoPlanRevision{ID: "rev-1", TaskID: "lado-task-1", Number: 2, SHA256: "sha-1"}, protected: []string{".github/**", "**/AGENTS.md"}},
		blobs:   fakeRecheckBlobs{"sha-1": []byte(plan)},
		dataDir: t.TempDir(),
		lang:    &fakeLanguage{lang: domain.LadoResponseLanguageKorean},
	}
	path, err := writePlanFile(f.dataDir, "rev-1", []byte(plan))
	if err != nil {
		t.Fatal(err)
	}
	f.planFile = path
	for id, request := range map[domain.SessionID]domain.LadoRunRequest{
		"single":      {Entry: "lado-queue-1", Attempt: 1},
		"part-a":      {Entry: "lado-queue-1", Role: domain.LadoRolePart, Part: "a", Attempt: 1},
		"part-b":      {Entry: "lado-queue-1", Role: domain.LadoRolePart, Part: "b", Attempt: 1},
		"merge-a":     {Entry: "lado-queue-1", Role: domain.LadoRoleMerge, Part: "a", Attempt: 1},
		"resolve":     {Entry: "lado-queue-1", Role: domain.LadoRoleMerge, Attempt: 1},
		"integration": {Entry: "lado-queue-1", Role: domain.LadoRoleIntegration, Attempt: 1},
	} {
		f.store.sessions[id] = domain.SessionRecord{ID: id, ProjectID: "lado", Kind: domain.KindWorker, Harness: harness, ClientRequestID: domain.LadoRunClientRequestID(request)}
	}
	f.store.sessions["gardener"] = domain.SessionRecord{ID: "gardener", ProjectID: "lado", Kind: domain.KindWorker, Harness: harness,
		ClientRequestID: domain.LadoGardenerClientRequestID("lado", "run-1", 1)}
	return f
}

func (f *recheckFixture) source() PromptSource {
	return PromptSource{
		Settings: f.store, Sessions: f.store, Policies: f.store, Language: f.lang,
		Plans: RunPlans{Store: f.runs, Blobs: f.blobs, DataDir: f.dataDir},
	}
}

func standing(t *testing.T, p PromptSource, kind domain.SessionKind, id domain.SessionID, harness domain.AgentHarness) domain.LadoStandingSection {
	t.Helper()
	project := domain.ProjectID("lado")
	if rec, ok := p.Sessions.(languageStore).sessions[id]; ok {
		project = rec.ProjectID
	}
	got, err := p.Standing(context.Background(), kind, project, id, harness)
	if err != nil {
		t.Fatalf("Standing %s: %v", id, err)
	}
	return got
}

func TestRecheckRunWorkerRoles(t *testing.T) {
	f := newRecheckFixture(t, domain.HarnessClaudeCode, recheckPlan)
	p := f.source()
	planPath := filepath.ToSlash(f.planFile)
	common := []string{
		recheckHeading + "\n\n- Response language: write everything you say to the developer in " + domain.LadoResponseLanguageKorean.Name() + ".\n",
		"read again issue github:o/r#7, plan revision 2 (rev-1) and the pinned plan at " + planPath + ".",
		"Protected paths: change them only where the approved plan names them:\n  - `.github/**`\n  - `**/AGENTS.md`",
		recheckNoBasePush, recheckNoMerge, recheckNoOutsideWork,
	}
	for _, c := range []struct {
		id      domain.SessionID
		want    []string
		notWant []string
	}{
		{"part-a", []string{"part `a`", recheckScopeOwn, "Step 1: Add the store method", "Step 2: Test the store method", "  - `back/a/**`"},
			[]string{"`front/**`", "`docs/**`", "Step 3", recheckScopeMerge}},
		{"part-b", []string{"part `b`", recheckScopeOwn, "Step 3: Build the screen", "  - `front/**`"},
			[]string{"`back/a/**`", "Step 1", recheckScopeMerge}},
		{"merge-a", []string{"merge worker of part `a`", recheckScopeMerge, "leave the changes that come in by merging", "Step 1:", "  - `back/a/**`"},
			[]string{"`front/**`", "`docs/**`", recheckScopeOwn}},
		{"resolve", []string{"resolve worker", recheckScopeMerge, "  - `back/a/**`", "  - `front/**`", "  - `docs/**`"},
			[]string{"Step ", recheckScopeOwn}},
		{"integration", []string{"integration worker", recheckScopeOwn, recheckLeftStepsTitle, "Step 4: Wire the daemon", "Step 5: Write the documents", "  - `back/a/**`", "  - `front/**`", "  - `docs/**`"},
			[]string{"Step 1", "Step 3", recheckScopeMerge}},
		{"single", []string{"whole approved plan", recheckScopeOwn, "Step 1:", "Step 5:", "  - `docs/**`"},
			[]string{recheckScopeMerge}},
	} {
		got := standing(t, p, domain.KindWorker, c.id, domain.HarnessClaudeCode)
		if !strings.HasPrefix(got.Recheck, recheckHeading) {
			t.Fatalf("%s: recheck = %q, want the block", c.id, got.Recheck)
		}
		for _, want := range append(append([]string{}, common...), c.want...) {
			if !strings.Contains(got.Recheck, want) {
				t.Errorf("%s: recheck lacks %q:\n%s", c.id, want, got.Recheck)
			}
		}
		for _, notWant := range c.notWant {
			if strings.Contains(got.Recheck, notWant) {
				t.Errorf("%s: recheck has %q:\n%s", c.id, notWant, got.Recheck)
			}
		}
		if strings.Contains(got.Text, recheckHeading) {
			t.Errorf("%s: a Claude Code session's text has the block", c.id)
		}
	}
}

func TestRecheckOtherRoles(t *testing.T) {
	f := newRecheckFixture(t, domain.HarnessClaudeCode, recheckPlan)
	p := f.source()
	language := "- Response language: write everything you say to the developer in " + domain.LadoResponseLanguageKorean.Name() + "."
	for _, c := range []struct {
		kind domain.SessionKind
		id   domain.SessionID
		want []string
	}{
		{domain.KindOrchestrator, "lado-orchestrator", []string{recheckOrchRole, recheckOrchNoEdit, "`ao lado relay`", recheckOrchNoApprove, "`ao lado bundle propose`", recheckOrchFeatures}},
		{domain.KindWorker, "designer", []string{"plan designer for LADO plan request req-1", recheckPlanReadOnly, "`ao lado plan submit --request req-1`"}},
		{domain.KindWorker, "critic", []string{"plan critic for LADO plan request req-1", recheckPlanReadOnly, "`ao lado plan critique submit --request req-1`"}},
		{domain.KindWorker, "gardener", []string{"knowledge gardener for project lado (run run-1)", recheckGardenerNoWork}},
	} {
		got := standing(t, p, c.kind, c.id, domain.HarnessClaudeCode)
		if !strings.HasPrefix(got.Recheck, recheckHeading+"\n\n"+language+"\n") {
			t.Fatalf("%s: recheck does not start with the language line:\n%s", c.id, got.Recheck)
		}
		for _, want := range c.want {
			if !strings.Contains(got.Recheck, want) {
				t.Errorf("%s: recheck lacks %q:\n%s", c.id, want, got.Recheck)
			}
		}
		if strings.Contains(got.Recheck, "affected_paths") {
			t.Errorf("%s: recheck has a run worker's scope:\n%s", c.id, got.Recheck)
		}
	}
	// An orchestrator outside LADO mode and a worker LADO did not start get
	// the language line only.
	for _, c := range []struct {
		kind domain.SessionKind
		id   domain.SessionID
	}{{domain.KindOrchestrator, "plain-orchestrator"}, {domain.KindWorker, "plain-worker"}} {
		if got := standing(t, p, c.kind, c.id, domain.HarnessClaudeCode); got.Recheck != recheckHeading+"\n\n"+language {
			t.Errorf("%s: recheck = %q, want the language line only", c.id, got.Recheck)
		}
	}
}

func TestRecheckCodexBlockSitsBeforeTheLanguageSection(t *testing.T) {
	f := newRecheckFixture(t, domain.HarnessCodex, recheckPlan)
	p := f.source()
	language := ResponseLanguageSection(domain.LadoResponseLanguageKorean)
	for _, id := range []domain.SessionID{"part-a", "designer"} {
		got := standing(t, p, domain.KindWorker, id, domain.HarnessCodex)
		block := strings.Replace(got.Recheck, "- Response language: write everything you say to the developer in "+domain.LadoResponseLanguageKorean.Name()+".\n", "", 1)
		if block == got.Recheck {
			t.Fatalf("%s: recheck has no language line:\n%s", id, got.Recheck)
		}
		if !strings.HasSuffix(got.Text, block+"\n\n"+language) {
			t.Fatalf("%s: text does not end with the block and then the language section:\n%s", id, got.Text)
		}
		if strings.Count(got.Text, recheckHeading) != 1 {
			t.Fatalf("%s: text has the block %d times", id, strings.Count(got.Text, recheckHeading))
		}
	}
	// A block that is only the language line adds nothing to Codex's text.
	if got := standing(t, p, domain.KindWorker, "plain-worker", domain.HarnessCodex); strings.Contains(got.Text, recheckHeading) || got.Recheck == "" {
		t.Fatalf("plain Codex worker: text %q, recheck %q; want no block in the text", got.Text, got.Recheck)
	}
	// The harness the row names decides when the caller passes none.
	if got := standing(t, p, domain.KindWorker, "part-a", ""); !strings.Contains(got.Text, recheckHeading) {
		t.Fatal("a Codex row with no harness passed lacks the block in its text")
	}
	// Without a language source, the block ends the text. The single
	// worker's rules text keeps its text from being empty.
	p.Language = nil
	got := standing(t, p, domain.KindWorker, "single", domain.HarnessCodex)
	if !strings.HasSuffix(got.Text, got.Recheck) || !strings.HasPrefix(got.Recheck, recheckHeading+"\n\n- You are") && !strings.HasPrefix(got.Recheck, recheckHeading+"\n\n- Your context") {
		t.Fatalf("without a language: text %q, recheck %q", got.Text, got.Recheck)
	}
}

func TestRecheckLeftOutWithoutPlansOrText(t *testing.T) {
	f := newRecheckFixture(t, domain.HarnessCodex, recheckPlan)
	p := f.source()
	p.Plans = nil
	without := standing(t, p, domain.KindWorker, "part-a", domain.HarnessCodex)
	if without.Recheck != "" || strings.Contains(without.Text, recheckHeading) {
		t.Fatalf("no Plans: %+v, want no block", without)
	}
	// A session with no text: no language source and no LADO section.
	p = f.source()
	p.Language = nil
	if got := standing(t, p, domain.KindWorker, "plain-worker", domain.HarnessClaudeCode); got.Text != "" || got.Recheck != "" {
		t.Fatalf("empty session: %+v, want nothing", got)
	}
	// A session that is no orchestrator or worker gets nothing.
	if got := standing(t, f.source(), domain.SessionKind("other"), "part-a", domain.HarnessClaudeCode); got.Recheck != "" {
		t.Fatalf("other kind: recheck %q", got.Recheck)
	}
}

func TestRecheckFailuresKeepTheSession(t *testing.T) {
	f := newRecheckFixture(t, domain.HarnessCodex, recheckPlan)
	f.runs.protectedErr = errors.New("snapshot unreadable")
	got := standing(t, f.source(), domain.KindWorker, "part-a", domain.HarnessCodex)
	if got.Recheck == "" || strings.Contains(got.Recheck, "Protected paths") || !strings.Contains(got.Recheck, "`back/a/**`") {
		t.Fatalf("protected paths error: recheck %q, want the block without the protected paths", got.Recheck)
	}

	// A plan blob LADO cannot read leaves the block out, not the section.
	delete(f.blobs, "sha-1")
	got = standing(t, f.source(), domain.KindWorker, "part-a", domain.HarnessCodex)
	if got.Recheck != "" || strings.Contains(got.Text, recheckHeading) || got.Text == "" {
		t.Fatalf("missing blob: %+v, want the section without a block", got)
	}

	// A part the plan does not have leaves the block out too.
	f.blobs["sha-1"] = []byte(recheckPlan)
	f.store.sessions["part-x"] = domain.SessionRecord{ID: "part-x", ProjectID: "lado", Kind: domain.KindWorker, Harness: domain.HarnessCodex,
		ClientRequestID: domain.LadoRunClientRequestID(domain.LadoRunRequest{Entry: "lado-queue-1", Role: domain.LadoRolePart, Part: "x", Attempt: 1})}
	if got := standing(t, f.source(), domain.KindWorker, "part-x", domain.HarnessCodex); got.Recheck != "" {
		t.Fatalf("unknown part: recheck %q", got.Recheck)
	}
}

func TestRecheckWithoutPlanFileNamesTheApprovedPlan(t *testing.T) {
	f := newRecheckFixture(t, domain.HarnessClaudeCode, recheckPlan)
	if err := os.Chmod(f.planFile, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(f.planFile); err != nil {
		t.Fatal(err)
	}
	got := standing(t, f.source(), domain.KindWorker, "single", domain.HarnessClaudeCode)
	if !strings.Contains(got.Recheck, "the approved plan in your first message") || strings.Contains(got.Recheck, "plan.md") {
		t.Fatalf("recheck without plan.md:\n%s", got.Recheck)
	}
}

// bigRecheckPlan is a single plan with steps long steps and paths long
// paths.
func bigRecheckPlan(steps, paths int) string {
	var b strings.Builder
	b.WriteString("---\ntask: lado-task-1\nissue: github:o/r#7\nbase_ref: main\nsteps:\n")
	for i := range steps {
		fmt.Fprintf(&b, "  - Step text %d %s\n", i+1, strings.Repeat("long words ", 30))
	}
	b.WriteString("acceptance_criteria:\n  - It works\naffected_paths:\n")
	for i := range paths {
		fmt.Fprintf(&b, "  - backend/internal/service/%s/file%d.go\n", strings.Repeat("deep", 30), i)
	}
	b.WriteString("test_commands: []\nrisk: low\npermission_ceiling: auto\nreview:\n  required: false\nplan_source: issue\n---\n\nPlan.\n")
	return b.String()
}

func TestRecheckTruncatesLongPlans(t *testing.T) {
	f := newRecheckFixture(t, domain.HarnessCodex, bigRecheckPlan(30, 100))
	f.runs.protected = nil
	for i := range 60 {
		f.runs.protected = append(f.runs.protected, fmt.Sprintf("protected/%02d/**", i))
	}
	got := standing(t, f.source(), domain.KindWorker, "single", domain.HarnessCodex)
	if len(got.Recheck) > recheckMaxBytes {
		t.Fatalf("recheck is %d bytes, over %d", len(got.Recheck), recheckMaxBytes)
	}
	if n := strings.Count(got.Recheck, "  - Step "); n != recheckMaxSteps {
		t.Fatalf("recheck has %d steps, want %d", n, recheckMaxSteps)
	}
	if strings.Count(got.Recheck, "backend/internal/service/") > recheckMaxPaths {
		t.Fatal("recheck has more paths than the cap")
	}
	for _, line := range strings.Split(got.Recheck, "\n") {
		if strings.Contains(line, "Step ") && utf8.RuneCountInString(strings.TrimPrefix(line, "  - ")) > recheckStepRunes {
			t.Fatalf("step line over %d runes: %q", recheckStepRunes, line)
		}
	}
	for _, want := range []string{"more; see plan.md.", "Step 1:", "`protected/00/**`", recheckNoOutsideWork, "more; see the protected paths rule"} {
		if !strings.Contains(got.Recheck, want) {
			t.Errorf("recheck lacks %q:\n%s", want, got.Recheck)
		}
	}
	// The protected paths are cut last: all 40 of the cap stay.
	if n := strings.Count(got.Recheck, "`protected/"); n != recheckMaxPaths {
		t.Errorf("recheck keeps %d protected paths, want %d", n, recheckMaxPaths)
	}
	// Codex's text keeps the same bound.
	start := strings.Index(got.Text, recheckHeading)
	end := strings.Index(got.Text, responseLanguageHeading)
	if start < 0 || end < start || end-start > recheckMaxBytes {
		t.Fatalf("Codex text block from %d to %d", start, end)
	}

	// The same inputs give the same bytes.
	again := standing(t, f.source(), domain.KindWorker, "single", domain.HarnessCodex)
	if again.Recheck != got.Recheck || again.Text != got.Text {
		t.Fatal("the block changed between two builds with the same inputs")
	}
}

// The block's protected paths are the approved snapshot's: a rule changed
// after approval does not reach it.
func TestRecheckKeepsTheSnapshotProtectedPaths(t *testing.T) {
	pf := newPlanFixture(t)
	ctx := context.Background()
	pf.policy.content = []byte(`{"compiler":"lado-policy/3","validators":[{"ruleId":"paths.protected","kind":"protected_paths","config":{"globs":["snapshot/**"]}}]}`)
	task, rev := approvedRun(t, pf)
	if _, err := pf.svc.RunInput(ctx, task); err != nil {
		t.Fatalf("RunInput: %v", err)
	}
	// The rule as it is now names other globs.
	pf.policy.content = []byte(`{"compiler":"lado-policy/3","validators":[{"ruleId":"paths.protected","kind":"protected_paths","config":{"globs":["current/**"]}}]}`)

	store := languageStore{sessions: map[domain.SessionID]domain.SessionRecord{
		"worker-1": {ID: "worker-1", ProjectID: "demo", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, ClientRequestID: domain.LadoClientRequestID(task.Queue.ID, 1)},
	}}
	p := PromptSource{
		Settings: store, Sessions: store, Policies: store, Language: &fakeLanguage{lang: domain.LadoResponseLanguageKorean},
		Plans: RunPlans{Store: pf.store, Blobs: pf.blobs, DataDir: pf.dataDir},
	}
	got, err := p.Standing(ctx, domain.KindWorker, "demo", "worker-1", domain.HarnessClaudeCode)
	if err != nil {
		t.Fatalf("Standing: %v", err)
	}
	planFile := filepath.ToSlash(filepath.Join(pf.dataDir, "lado", "runs", string(rev.ID), PlanFileName))
	for _, want := range []string{"`snapshot/**`", "`backend/**`", "Step 1: Add the login route", planFile, string(rev.ID)} {
		if !strings.Contains(got.Recheck, want) {
			t.Errorf("recheck lacks %q:\n%s", want, got.Recheck)
		}
	}
	if strings.Contains(got.Recheck, "current/**") {
		t.Errorf("recheck has the current rule's globs:\n%s", got.Recheck)
	}
}
