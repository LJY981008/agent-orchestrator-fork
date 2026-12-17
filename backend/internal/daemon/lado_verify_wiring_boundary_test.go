package daemon

import (
	"context"
	"errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoverify"
)

type fakeBoundaryStore struct {
	task     domain.LadoTask
	project  domain.ProjectRecord
	snapshot *domain.LadoPolicySnapshot
	err      error
}

func (f fakeBoundaryStore) LadoTask(_ context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error) {
	return f.task, id == f.task.ID, f.err
}

func (f fakeBoundaryStore) GetProject(_ context.Context, id string) (domain.ProjectRecord, bool, error) {
	return f.project, id == f.project.ID, nil
}

func (f fakeBoundaryStore) LadoPolicySnapshot(_ context.Context, approval domain.LadoPlanApprovalID) (domain.LadoPolicySnapshot, bool, error) {
	if f.snapshot == nil || approval != f.snapshot.ApprovalID {
		return domain.LadoPolicySnapshot{}, false, nil
	}
	return *f.snapshot, true, nil
}

// The boundary review's model is the approved snapshot's boundary_review
// value, with the project's reviewer harness beside it; a snapshot without
// the value, or no snapshot, leaves AO's default.
func TestLadoBoundaryReviewerReadsTheApprovedValueAndTheProjectReviewer(t *testing.T) {
	ctx := context.Background()
	exec := domain.LadoExecution{SessionID: "w-1", TaskID: "lado-task-1", PlanApprovalID: "lado-approval-1"}
	task := domain.LadoTask{ID: "lado-task-1", ProjectID: "demo"}
	codexWorker := domain.ProjectRecord{ID: "demo"}
	codexWorker.Config.Worker.Harness = domain.HarnessCodex
	snapshot := func(content string) *domain.LadoPolicySnapshot {
		return &domain.LadoPolicySnapshot{ID: "lado-snapshot-1", ApprovalID: "lado-approval-1", Content: []byte(content)}
	}
	for _, c := range []struct {
		name  string
		store fakeBoundaryStore
		want  ladoverify.BoundaryAgent
	}{
		{"value", fakeBoundaryStore{task: task, project: codexWorker,
			snapshot: snapshot(`{"stages":{"boundary_review":{"harness":"codex","model":"gpt-5.5","effort":"high"}}}`)},
			ladoverify.BoundaryAgent{Harness: domain.HarnessCodex, Config: domain.AgentConfig{Model: "gpt-5.5", Effort: "high"}, ProjectReviewer: domain.ReviewerCodex}},
		{"lado-policy/4 snapshot", fakeBoundaryStore{task: task, project: domain.ProjectRecord{ID: "demo"},
			snapshot: snapshot(`{"stages":{"integration":{"model":"opus"}}}`)},
			ladoverify.BoundaryAgent{ProjectReviewer: domain.FallbackReviewerHarness}},
		{"approval before rules", fakeBoundaryStore{task: task, project: codexWorker},
			ladoverify.BoundaryAgent{ProjectReviewer: domain.ReviewerCodex}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := ladoBoundaryReviewer{store: c.store}.BoundaryReviewAgent(ctx, exec)
			if err != nil || got != c.want {
				t.Fatalf("BoundaryReviewAgent = %+v, %v; want %+v", got, err, c.want)
			}
		})
	}

	if _, err := (ladoBoundaryReviewer{store: fakeBoundaryStore{task: task, project: codexWorker, snapshot: snapshot("{")}}).BoundaryReviewAgent(ctx, exec); err == nil {
		t.Fatal("a snapshot LADO cannot decode passed")
	}
	if _, err := (ladoBoundaryReviewer{store: fakeBoundaryStore{task: task, err: errors.New("disk")}}).BoundaryReviewAgent(ctx, exec); err == nil {
		t.Fatal("a task read error passed")
	}
	if _, err := (ladoBoundaryReviewer{store: fakeBoundaryStore{task: task, project: domain.ProjectRecord{ID: "other"}}}).BoundaryReviewAgent(ctx, exec); err == nil {
		t.Fatal("a missing project passed")
	}
}
