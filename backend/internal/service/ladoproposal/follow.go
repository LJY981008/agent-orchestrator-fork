package ladoproposal

import (
	"context"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// unconfirmedWait is how long an unconfirmed proposal waits for its task
// before it is interrupted: the task service's Get does not tell a pending
// task, which may still link its issue, from one its recovery removed.
const unconfirmedWait = 24 * time.Hour

// follow goes on with the approved issue proposals whose task is not
// closed yet, of every project. An unconfirmed one moves to filed once its
// task has the issue, and interrupted once no task shows for
// unconfirmedWait; the developer then retries or rejects it. A filed one
// whose task ended or was removed is closed, which frees its key; else its
// plan is requested once. Filing and interrupted proposals keep their key
// and are left alone.
func (s *Service) follow(ctx context.Context) {
	if s.deps.Tasks == nil {
		return
	}
	s.decideMu.Lock()
	defer s.decideMu.Unlock()
	proposals, err := s.deps.Store.ListLadoRuleProposals(ctx, domain.LadoRuleProposalFilter{State: domain.LadoRuleProposalApproved, All: true})
	if err != nil {
		if ctx.Err() == nil {
			s.deps.Log.Warn("lado rule proposals: list the approvals to follow", "err", err)
		}
		return
	}
	for _, p := range proposals {
		if ctx.Err() != nil {
			return
		}
		if p.Kind != domain.LadoRuleProposalIssue || p.ClosedAt != nil ||
			(p.FilingState != domain.LadoRuleFilingFiled && p.FilingState != domain.LadoRuleFilingUnconfirmed) {
			continue
		}
		if err := s.followIssue(ctx, p); err != nil && ctx.Err() == nil {
			s.deps.Log.Warn("lado rule proposals: follow an approval", "proposal", p.ID, "err", err)
		}
	}
}

func (s *Service) followIssue(ctx context.Context, p domain.LadoRuleProposal) error {
	now := s.now()
	task, found, err := s.issueTask(ctx, p.TaskID)
	if err != nil {
		return err
	}
	if p.FilingState == domain.LadoRuleFilingUnconfirmed {
		if !found || task.IssueRef == "" {
			if p.DecidedAt != nil && now.Sub(*p.DecidedAt) >= unconfirmedWait {
				_, err := s.deps.Store.SetLadoRuleProposalFiling(ctx, p.ID, domain.LadoRuleFilingUnconfirmed, domain.LadoRuleFilingInterrupted, "", "")
				return err
			}
			return nil
		}
		ok, err := s.deps.Store.SetLadoRuleProposalFiling(ctx, p.ID, domain.LadoRuleFilingUnconfirmed, domain.LadoRuleFilingFiled, task.ID, string(task.IssueRef))
		if err != nil || !ok {
			return err
		}
		p.FilingState, p.IssueRef = domain.LadoRuleFilingFiled, string(task.IssueRef)
	}
	if !found || domain.LadoUpstreamSyncTaskClosed(task.StateAt(now)) {
		_, err := s.deps.Store.CloseLadoRuleProposalIssue(ctx, p.ID, now)
		return err
	}
	s.requestPlan(ctx, p, task)
	return nil
}

// issueTask reads a proposal's task; found is false when the task service
// does not know it.
func (s *Service) issueTask(ctx context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error) {
	if id == "" {
		return domain.LadoTask{}, false, nil
	}
	task, err := s.deps.Tasks.Get(ctx, id)
	var apiErr *apierr.Error
	switch {
	case err == nil:
		return task, true, nil
	case errors.As(err, &apiErr) && apiErr.Kind == apierr.KindNotFound:
		return domain.LadoTask{}, false, nil
	}
	return domain.LadoTask{}, false, errors.Errorf("read the task %s: %w", id, err)
}
