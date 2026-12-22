package ladoskillproposal

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// follow goes on with the approved proposals whose plan LADO has not
// requested yet, of every project: an unconfirmed one moves to filed once
// its task has the issue, and interrupted once the task's own recovery
// removed the task; a filed one whose task is open gets its plan requested.
// A plan request counts only when LADO calls RequestPlan; after
// LadoSkillProposalPlanAttemptsMax the store stops returning the proposal
// and its error stays on the card.
func (s *Service) follow(ctx context.Context) {
	s.decideMu.Lock()
	defer s.decideMu.Unlock()
	proposals, err := s.deps.Store.ListLadoSkillProposalsToFollow(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.deps.Log.Warn("lado skill proposals: list the approvals to follow", "err", err)
		}
		return
	}
	for _, p := range proposals {
		if ctx.Err() != nil {
			return
		}
		if err := s.followOne(ctx, p); err != nil && ctx.Err() == nil {
			s.deps.Log.Warn("lado skill proposals: follow an approval", "proposal", p.ID, "err", err)
		}
	}
}

func (s *Service) followOne(ctx context.Context, p domain.LadoSkillProposal) error {
	var task domain.LadoTask
	found := false
	if p.TaskID != "" {
		t, ok, err := s.deps.Store.LadoTask(ctx, p.TaskID)
		if err != nil {
			return err
		}
		task, found = t, ok
	}
	if !found {
		if p.FilingState == domain.LadoSkillProposalUnconfirmed {
			// The task's recovery removed the task: the developer retries or
			// rejects.
			_, err := s.deps.Store.SetLadoSkillProposalFiling(ctx, p.ID, domain.LadoSkillProposalUnconfirmed, domain.LadoSkillProposalInterrupted, "", "")
			return err
		}
		return nil
	}
	if p.FilingState == domain.LadoSkillProposalUnconfirmed {
		if task.IssueRef == "" {
			return nil
		}
		ok, err := s.deps.Store.SetLadoSkillProposalFiling(ctx, p.ID, domain.LadoSkillProposalUnconfirmed, domain.LadoSkillProposalFiled, task.ID, string(task.IssueRef))
		if err != nil || !ok {
			return err
		}
		p.FilingState, p.IssueRef = domain.LadoSkillProposalFiled, string(task.IssueRef)
	}
	if p.FilingState != domain.LadoSkillProposalFiled || !openTask(task) {
		return nil
	}
	s.requestPlan(ctx, p, task)
	return nil
}

// requestPlan requests the plan of a filed proposal's task once. A plan
// request the task already has (the developer asked first) is recorded
// without a call. A failed request keeps its error for the next look.
func (s *Service) requestPlan(ctx context.Context, p domain.LadoSkillProposal, task domain.LadoTask) {
	if task.IssueRef == "" || !openTask(task) || !p.PlanRequestedAt.IsZero() || p.PlanAttempts >= domain.LadoSkillProposalPlanAttemptsMax {
		return
	}
	requests, err := s.deps.Store.ListLadoPlanRequests(ctx, task.ID)
	if err != nil {
		s.deps.Log.Warn("lado skill proposals: read the task's plan requests", "proposal", p.ID, "task", task.ID, "err", err)
		return
	}
	if len(requests) > 0 {
		at := requests[0].RequestedAt
		for _, r := range requests[1:] {
			if r.RequestedAt.Before(at) {
				at = r.RequestedAt
			}
		}
		if at.IsZero() {
			at = s.now()
		}
		if err := s.deps.Store.SetLadoSkillProposalPlan(ctx, p.ID, at.UTC(), p.PlanAttempts, ""); err != nil {
			s.deps.Log.Warn("lado skill proposals: record the plan request", "proposal", p.ID, "err", err)
		}
		return
	}
	attempts := p.PlanAttempts + 1
	if _, err := s.deps.Tasks.RequestPlan(ctx, ladotask.PlanRequestInput{TaskID: task.ID}); err != nil {
		s.deps.Log.Warn("lado skill proposals: request the plan", "proposal", p.ID, "task", task.ID, "attempt", attempts, "err", err)
		if err := s.deps.Store.SetLadoSkillProposalPlan(ctx, p.ID, zeroTime, attempts, planErrorText(err)); err != nil {
			s.deps.Log.Warn("lado skill proposals: record the failed plan request", "proposal", p.ID, "err", err)
		}
		return
	}
	if err := s.deps.Store.SetLadoSkillProposalPlan(ctx, p.ID, s.now(), attempts, ""); err != nil {
		s.deps.Log.Warn("lado skill proposals: record the plan request", "proposal", p.ID, "err", err)
	}
}
