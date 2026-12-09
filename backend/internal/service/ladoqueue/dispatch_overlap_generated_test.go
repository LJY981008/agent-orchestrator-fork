package ladoqueue

import (
	"context"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// #128: two tasks that both change the generated API files do not hold each
// other back, even in a project that set its own ignore globs without them;
// the integration worker makes the files again. Another shared path still
// holds the second back.
func TestGeneratedFilesHoldNoTaskBack(t *testing.T) {
	for _, c := range []struct {
		name  string
		paths []string
		waits bool
	}{
		{"generated files only", []string{"backend/internal/httpd/apispec/openapi.yaml", "frontend/src/api/schema.ts", "backend/internal/storage/sqlite/gen/**"}, false},
		{"a shared source file", []string{"frontend/src/api/schema.ts", "backend/internal/httpd/api.go"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			sf := newOverlapFixture(t)
			if err := sf.db.SetLadoProjectOverlap(context.Background(), "proj-1", true, []string{"docs/**"}, domain.LadoAuditEvent{
				At: t0, Actor: "test", Action: "project.overlap_changed", SubjectKind: "project", SubjectID: "proj-1",
			}); err != nil {
				t.Fatalf("set the project's own ignore globs: %v", err)
			}
			sf.tasks.input.PlanText = pathsPlan(c.paths...)
			sf.tasks.revisionPaths = map[domain.LadoPlanRevisionID][]string{"rev-2": c.paths}
			sf.tick(t, t0)
			sf.queueTask(t, "9", "proj-1")

			sf.tick(t, t0.Add(time.Minute))

			if c.waits {
				sf.requireWaitsForTask1(t, "9")
				return
			}
			if entry := sf.entry(t, "9"); entry.DispatchedSessionID == "" {
				t.Fatalf("entry = %+v, want it dispatched beside task-1", entry)
			}
		})
	}
}
