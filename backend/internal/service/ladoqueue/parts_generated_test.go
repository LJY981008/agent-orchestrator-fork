package ladoqueue

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// generatedPlanText is a plan of task-1 whose two parts each regenerate the
// API contract (#128), a project generated file, beside paths of their own.
const generatedPlanText = `---
task: task-1
issue: "github:acme/app#12"
base_ref: main
steps:
  - Add the service
  - Add the page
  - Check everything together
acceptance_criteria:
  - works
affected_paths:
  - "svc/**"
  - "web/**"
  - "backend/internal/httpd/apispec/openapi.yaml"
  - "frontend/src/api/schema.ts"
test_commands: []
risk: low
permission_ceiling: auto
review:
  required: false
plan_source: issue
parts:
  - id: a
    title: Service
    steps: [1]
    affected_paths: ["svc/**", "backend/internal/httpd/apispec/openapi.yaml", "frontend/src/api/schema.ts"]
  - id: b
    title: Page
    steps: [2]
    affected_paths: ["web/**", "backend/internal/httpd/apispec/openapi.yaml", "frontend/src/api/schema.ts"]
---

# Plan
`

// newGeneratedFixture is the parts fixture running generatedPlanText in a
// project that set its own overlap ignore globs, without the generated files.
func newGeneratedFixture(t *testing.T) *partsFixture {
	t.Helper()
	pf := newPartsFixture(t)
	pf.tasks.input.PlanText = generatedPlanText
	if err := pf.db.SetLadoProjectOverlap(context.Background(), "proj-1", true, []string{"docs/**"}, domain.LadoAuditEvent{
		At: t0, Actor: "test", Action: "project.overlap_changed", SubjectKind: "project", SubjectID: "proj-1",
	}); err != nil {
		t.Fatalf("set the project's overlap ignore globs: %v", err)
	}
	return pf
}

// Two parts that change the same generated files differently start at once
// even though the project's own ignore globs leave the generated files out,
// and merge without a merge worker: the integration branch keeps its side of
// the generated files, which the integration worker makes again, and takes
// the second part's other changes; the merge is audited with the files.
func TestPartsChangingTheSameGeneratedFilesMergeWithoutAMergeWorker(t *testing.T) {
	pf := newGeneratedFixture(t)
	integration := domain.LadoIntegrationBranch("task-1", storeEntry)

	pf.tick(t, t0)
	if want := []string{"lado:lado-queue-1/a/1", "lado:lado-queue-1/b/1"}; !slices.Equal(spawnIDs(pf.sessions.spawned()), want) {
		t.Fatalf("spawned %v, want a and b at once: generated files never hold a part back", spawnIDs(pf.sessions.spawned()))
	}
	parts := pf.parts(t, storeEntry)

	commitOn(t, pf.repo, "lado/task-1/1/a", map[string]string{
		"svc/a.go": "package svc\n", "backend/internal/httpd/apispec/openapi.yaml": "a\n", "frontend/src/api/schema.ts": "a\n",
	})
	pf.reportDone(t, parts["a"].SessionID, "added the service")
	pf.tick(t, t0.Add(time.Minute))
	afterA := pf.branch(t, integration)
	if a := pf.parts(t, storeEntry)["a"]; a.State != domain.LadoPartMerged || a.MergedSHA != afterA {
		t.Fatalf("part a = %+v, integration %s", a, afterA)
	}

	bTip := commitOn(t, pf.repo, "lado/task-1/1/b", map[string]string{
		"web/b.tsx": "export {}\n", "backend/internal/httpd/apispec/openapi.yaml": "b\n", "frontend/src/api/schema.ts": "b\n",
	})
	pf.reportDone(t, parts["b"].SessionID, "added the page")
	pf.tick(t, t0.Add(2*time.Minute))
	b := pf.parts(t, storeEntry)["b"]
	head := pf.branch(t, integration)
	if b.State != domain.LadoPartMerged || b.MergeSessionID != "" || b.MergedSHA != head {
		t.Fatalf("part b = %+v, integration %s; want it merged by LADO", b, head)
	}
	for _, cfg := range pf.sessions.spawned() {
		if strings.Contains(cfg.ClientRequestID, "merge-") {
			t.Fatalf("a merge worker started: %s", cfg.ClientRequestID)
		}
	}
	if parents := strings.Fields(gitIn(t, pf.repo, nil, "rev-list", "--parents", "-n", "1", head)); !slices.Equal(parents[1:], []string{afterA, bTip}) {
		t.Fatalf("merge parents = %v, want a's merge then b's tip", parents[1:])
	}
	for file, want := range map[string]string{
		"backend/internal/httpd/apispec/openapi.yaml": "a", "frontend/src/api/schema.ts": "a", "svc/a.go": "package svc", "web/b.tsx": "export {}",
	} {
		if got := fileAt(t, pf.repo, head, file); got != want {
			t.Fatalf("%s on the integration branch = %q, want %q", file, got, want)
		}
	}
	pf.requireUntouched(t)

	type mergedEvent struct {
		Part      string   `json:"part"`
		Generated []string `json:"generatedResolved"`
	}
	var merged []mergedEvent
	for _, raw := range storeAudits(t, pf.storeFixture, "part.merged") {
		var ev mergedEvent
		if err := json.Unmarshal(raw, &ev); err != nil {
			t.Fatal(err)
		}
		merged = append(merged, ev)
	}
	if len(merged) != 2 || merged[0].Generated != nil ||
		!slices.Equal(merged[1].Generated, []string{"backend/internal/httpd/apispec/openapi.yaml", "frontend/src/api/schema.ts"}) {
		t.Fatalf("part.merged events = %+v, want b's with the generated files it kept", merged)
	}

	last := pf.sessions.spawned()[len(pf.sessions.spawned())-1]
	if last.ClientRequestID != "lado:lado-queue-1/integration/1" {
		t.Fatalf("last spawn = %s, want the integration worker", last.ClientRequestID)
	}
}

// A part that also conflicts in a file that is not generated goes to a merge
// worker as before, and LADO merges nothing of it.
func TestAConflictOutsideTheGeneratedFilesStillNeedsAMergeWorker(t *testing.T) {
	pf := newGeneratedFixture(t)
	integration := domain.LadoIntegrationBranch("task-1", storeEntry)
	pf.tick(t, t0)
	parts := pf.parts(t, storeEntry)

	commitOn(t, pf.repo, "lado/task-1/1/a", map[string]string{"frontend/src/api/schema.ts": "a\n", "shared.txt": "start\na\n"})
	pf.reportDone(t, parts["a"].SessionID, "added the service")
	pf.tick(t, t0.Add(time.Minute))
	afterA := pf.branch(t, integration)

	commitOn(t, pf.repo, "lado/task-1/1/b", map[string]string{"frontend/src/api/schema.ts": "b\n", "shared.txt": "start\nb\n"})
	pf.reportDone(t, parts["b"].SessionID, "added the page")
	pf.tick(t, t0.Add(2*time.Minute))
	b := pf.parts(t, storeEntry)["b"]
	if b.State != domain.LadoPartConflict || b.MergeSessionID == "" || b.MergeBranch != "lado/task-1/1/merge-b" {
		t.Fatalf("part b = %+v, want a merge worker on its conflict", b)
	}
	if got := pf.branch(t, integration); got != afterA {
		t.Fatalf("a conflicting merge moved the integration branch to %s", got)
	}
	pf.requireUntouched(t)
}
