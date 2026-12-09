package ladoverify

// Settling (decision l of the step 8 plan): once an execution's PR merged or
// closed, its verification ends. A merge of a head without an integration
// approval went around LADO, which the audit log records, for an execution
// dispatched under integration approval. A PR is settled per URL and state:
// a closed PR that opens again and merges, or a newer PR, settles again. An
// execution with several tracked PRs (#64) settles each on its own; the
// store settles the execution itself with the last of them.

import (
	"context"
	"encoding/json"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// settle records that the execution's merged or closed PR needs no more
// verification, and audits execution.merged_without_approval when the merged
// head had no integration approval and the execution was dispatched under
// integration approval. The store settles a PR in one state once, so the
// event is appended once. A merged PR goes to the database change service
// first (dbChangesSettled, #97); its error leaves the PR unsettled.
func (s *Service) settle(ctx context.Context, exec domain.LadoExecution) error {
	// #97: the database change service sees a merged PR first, as one
	// merged outside LADO with its pre-merge SQL not applied; until it can,
	// the PR stays unsettled and the next pass tells it again.
	if err := s.dbChangesSettled(ctx, exec); err != nil {
		return errors.Errorf("tell the database changes of the merged pull request: %w", err)
	}
	now := s.now()
	state := domain.PRStateClosed
	if exec.PR.Merged {
		state = domain.PRStateMerged
	}
	var audit *domain.LadoAuditEvent
	if exec.PR.Merged && exec.IntegrationGated && !exec.Integration.MergedHeadApproved {
		payload, err := json.Marshal(map[string]any{"task": exec.TaskID, "session": exec.SessionID, "pr": exec.PR.URL, "head": exec.PR.HeadSHA})
		if err != nil {
			return err
		}
		audit = &domain.LadoAuditEvent{
			At:          now,
			Actor:       "lado",
			Action:      "execution.merged_without_approval",
			SubjectKind: "execution",
			SubjectID:   string(exec.SessionID),
			Payload:     payload,
		}
	}
	if err := s.deps.Store.SettleLadoExecutionPR(ctx, exec.SessionID, exec.PR.URL, state, now, audit); err != nil {
		return errors.Errorf("settle the execution: %w", err)
	}
	s.storeEntryMetrics(ctx, exec)
	if exec.PR.Merged {
		// The merge moved the target: the other open executions into it
		// check their heads against it on the next pass (#53).
		s.markUrgent(ctx, exec)
	}
	if audit != nil {
		s.deps.Log.Warn("LADO saw a pull request merged without an integration approval", "task", exec.TaskID, "session", exec.SessionID, "pr", exec.PR.URL, "head", exec.PR.HeadSHA)
	}
	return nil
}
