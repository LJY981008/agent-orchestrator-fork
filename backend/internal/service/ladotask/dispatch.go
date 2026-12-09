package ladotask

// What LADO's dispatcher reads from a task before it starts the task's worker
// (docs/LJY-PRD/TDD.md §5.3): the issue as it reads now, and the plan and
// issue the developer approved, as LADO pinned them.

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// IssueCheck is a task's issue as it reads now.
type IssueCheck struct {
	// SHA256 hashes the issue's snapshot with its trusted comments, made as
	// a plan request makes it, so it equals the revision's
	// IssueSnapshotSHA256 while the issue and those comments are unchanged.
	SHA256 string
	State  domain.NormalizedIssueState
}

// IssueCheck reads the task's issue and its comments now and records what it
// saw on the task, so a closed issue shows on the task. A failed read is
// wrapped with the task; the clients keep their tokens to themselves, so it
// carries what the tracker answered and never a token.
func (s *Service) IssueCheck(ctx context.Context, task domain.LadoTask) (IssueCheck, error) {
	issue, comments, err := s.readIssueWithComments(ctx, task)
	if err != nil {
		return IssueCheck{}, errors.Errorf("check the issue of task %s: %w", task.ID, err)
	}
	snapshot, _ := domain.NewLadoIssueSnapshot(task.IssueRef, issue.Title, issue.Body, comments)
	return IssueCheck{SHA256: snapshot.SHA256(), State: issue.State}, nil
}

// RunInput is what a worker starts from. The dispatcher writes the prompt.
type RunInput struct {
	// PlanText is the approved revision's pinned plan file, front matter and
	// body, byte for byte.
	PlanText string
	// PlanFile is the read-only copy of PlanText that workers read again
	// after their context is summarized, <DataDir>/lado/runs/<revision>/plan.md
	// (plan_file.go); empty without a data dir.
	PlanFile string
	// IssueContext is the issue snapshot the revision was planned from,
	// rendered as the orchestrator's issue file: every text in its own fence.
	IssueContext string
	Revision     domain.LadoPlanRevision
	Approval     domain.LadoPlanApproval
	Snapshot     domain.LadoPolicySnapshot
	// Migrations are the task's open migration number reservations (#128),
	// by repository, track and number: the numbers its workers name their
	// new migration files with. The dispatcher adds the ones it reserves
	// just before it starts the first worker; later ticks and resolve
	// workers read them here again, after verification renumbered a clash.
	Migrations []domain.LadoMigrationReservation
	// GeneratedFiles are the project's generated files the plan's
	// affected_paths may change (#128), with the command that makes them
	// again: part workers leave them uncommitted, and the integration or
	// single worker regenerates them once on the latest base.
	GeneratedFiles []domain.LadoGeneratedFiles
}

// RunInput reads the inputs of the task's newest approval from what LADO
// pinned. It never reads the issue again: the worker starts from the issue
// the plan was made from, which a dispatch compares with IssueCheck first.
func (s *Service) RunInput(ctx context.Context, task domain.LadoTask) (RunInput, error) {
	approval := task.Plan.Approval
	if approval.ID == "" {
		return RunInput{}, errors.Errorf("task %s has no approved plan", task.ID)
	}
	rev, ok, err := s.deps.Store.LadoPlanRevision(ctx, approval.RevisionID)
	if err != nil {
		return RunInput{}, errors.Errorf("read plan revision %s: %w", approval.RevisionID, err)
	}
	if !ok || rev.SHA256 != approval.SHA256 {
		return RunInput{}, errors.Errorf("approval %s names no pinned revision %s", approval.ID, approval.RevisionID)
	}
	plan, err := s.deps.Blobs.Get(rev.SHA256, domain.LadoPlanMaxBytes)
	if err != nil {
		return RunInput{}, errors.Errorf("read the pinned plan of revision %s: %w", rev.ID, err)
	}
	var planFile string
	if s.deps.DataDir != "" {
		// The file is a copy of the plan the prompt carries: one LADO cannot
		// write leaves the prompt without its path and never holds the run.
		if planFile, err = writePlanFile(s.deps.DataDir, rev.ID, plan); err != nil {
			s.deps.Log.Warn("LADO could not keep the plan file a worker reads again; the worker starts without it",
				"task", task.ID, "revision", rev.ID, "err", err)
			planFile = ""
		}
	}
	// The revision keeps the hash of its request's issue snapshot.
	issue, err := s.pinnedIssue(rev.IssueSnapshotSHA256)
	if err != nil {
		return RunInput{}, errors.Errorf("read the pinned issue of revision %s: %w", rev.ID, err)
	}
	snapshot, ok, err := s.deps.Store.LadoPolicySnapshot(ctx, approval.ID)
	if err != nil {
		return RunInput{}, errors.Errorf("read the rule snapshot of approval %s: %w", approval.ID, err)
	}
	if !ok {
		return RunInput{}, errors.Errorf("approval %s has no rule snapshot", approval.ID)
	}
	migrations, err := s.deps.Store.ListLadoMigrationReservations(ctx, task.ProjectID, task.ID)
	if err != nil {
		return RunInput{}, errors.Errorf("read the migration reservations of task %s: %w", task.ID, err)
	}
	generated, err := s.planGeneratedFiles(ctx, task, plan)
	if err != nil {
		return RunInput{}, err
	}
	// The snapshot counts the trusted comments it left out, not the
	// untrusted ones.
	selection := domain.LadoCommentSelection{Omitted: issue.OmittedComments}
	return RunInput{
		PlanText:       string(plan),
		PlanFile:       planFile,
		IssueContext:   renderIssueFile(task, issue, rev.IssueSnapshotSHA256, selection),
		Revision:       rev,
		Approval:       approval,
		Snapshot:       snapshot,
		Migrations:     migrations,
		GeneratedFiles: generated,
	}, nil
}

// planGeneratedFiles returns the project's generated files that the pinned
// plan's affected_paths may change (domain.LadoGeneratedFilesFor), nil when
// it names none of them.
func (s *Service) planGeneratedFiles(ctx context.Context, task domain.LadoTask, content []byte) ([]domain.LadoGeneratedFiles, error) {
	settings, err := s.deps.Store.LadoProjectSettings(ctx, task.ProjectID)
	if err != nil {
		return nil, errors.Errorf("read the LADO settings of project %s: %w", task.ProjectID, err)
	}
	plan, _ := domain.ParseLadoPlan(content, domain.LadoPlanExpectations{})
	return domain.LadoGeneratedFilesFor(settings.GeneratedFiles(), plan.AffectedPaths), nil
}

// RevisionPaths returns the affected_paths of a pinned plan revision, read
// from its pinned file: what the dispatcher compares a queued task's paths
// with when another task's run of that revision is live.
func (s *Service) RevisionPaths(ctx context.Context, id domain.LadoPlanRevisionID) ([]string, error) {
	rev, ok, err := s.deps.Store.LadoPlanRevision(ctx, id)
	if err != nil {
		return nil, errors.Errorf("read plan revision %s: %w", id, err)
	}
	if !ok {
		return nil, errors.Errorf("plan revision %s not found", id)
	}
	content, err := s.deps.Blobs.Get(rev.SHA256, domain.LadoPlanMaxBytes)
	if err != nil {
		return nil, errors.Errorf("read the pinned plan of revision %s: %w", id, err)
	}
	plan, _ := domain.ParseLadoPlan(content, domain.LadoPlanExpectations{})
	return plan.AffectedPaths, nil
}
