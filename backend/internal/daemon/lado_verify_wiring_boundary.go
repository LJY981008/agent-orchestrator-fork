package daemon

// LADO fork: the boundary review's model (issue #106, docs/LJY-PRD/TDD.md
// §8.5). The AO review of a parts run's integration pull request runs with
// the boundary_review stage's value the developer approved in the run's
// rule snapshot, and only on the reviewer harness that value names.

import (
	"context"
	"encoding/json"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopolicy"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoverify"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var _ ladoverify.BoundaryReviewer = ladoBoundaryReviewer{}

// ladoBoundaryStore is what the boundary review's model reads (*store.Store):
// the run's task for its project, the project's reviewer configuration, and
// the rule snapshot the plan approval fixed.
type ladoBoundaryStore interface {
	LadoTask(ctx context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error)
	GetProject(ctx context.Context, id string) (domain.ProjectRecord, bool, error)
	LadoPolicySnapshot(ctx context.Context, approvalID domain.LadoPlanApprovalID) (domain.LadoPolicySnapshot, bool, error)
}

var _ ladoBoundaryStore = (*sqlite.Store)(nil)

// ladoBoundaryReviewer is the verification loop's BoundaryReviewer: the
// approved snapshot's boundary_review value (ladopolicy.SnapshotContent
// .BoundaryReviewAgent) and the project's reviewer harness
// (ProjectConfig.ResolveReviewerHarness of its worker harness), which runs
// the review when the plan names no reviewer. A snapshot from before LADO had
// rules, or one before lado-policy/5, has no value: the review runs with
// AO's default, as before the stage.
type ladoBoundaryReviewer struct {
	store ladoBoundaryStore
}

func (b ladoBoundaryReviewer) BoundaryReviewAgent(ctx context.Context, exec domain.LadoExecution) (ladoverify.BoundaryAgent, error) {
	task, ok, err := b.store.LadoTask(ctx, exec.TaskID)
	switch {
	case err != nil:
		return ladoverify.BoundaryAgent{}, errors.Errorf("read task %s: %w", exec.TaskID, err)
	case !ok:
		return ladoverify.BoundaryAgent{}, errors.Errorf("task %s not found", exec.TaskID)
	}
	project, ok, err := b.store.GetProject(ctx, string(task.ProjectID))
	switch {
	case err != nil:
		return ladoverify.BoundaryAgent{}, errors.Errorf("read project %s: %w", task.ProjectID, err)
	case !ok:
		return ladoverify.BoundaryAgent{}, errors.Errorf("project %s not found", task.ProjectID)
	}
	agent := ladoverify.BoundaryAgent{ProjectReviewer: project.Config.ResolveReviewerHarness(project.Config.Worker.Harness)}
	snapshot, ok, err := b.store.LadoPolicySnapshot(ctx, exec.PlanApprovalID)
	switch {
	case err != nil:
		return ladoverify.BoundaryAgent{}, errors.Errorf("read the rule snapshot of approval %s: %w", exec.PlanApprovalID, err)
	case !ok:
		return agent, nil
	}
	var content ladopolicy.SnapshotContent
	if err := json.Unmarshal(snapshot.Content, &content); err != nil {
		return ladoverify.BoundaryAgent{}, errors.Errorf("decode rule snapshot %s: %w", snapshot.ID, err)
	}
	stage := content.BoundaryReviewAgent()
	agent.Harness = stage.Harness
	agent.Config = domain.AgentConfig{Model: stage.Model, Effort: stage.Effort}
	return agent, nil
}
