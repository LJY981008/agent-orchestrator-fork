package ladoproposal

import (
	"context"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// approveIssue approves a pending issue proposal: it stores the approval
// first (a compare-and-swap, so a second approval is
// ErrLadoRuleProposalDecided), then has the task service file the issue
// with the developer's edits, and requests the task's plan.
//
// When nothing was made the proposal is pending again and the error
// returns. When the tracker did not confirm the issue the proposal keeps the
// task as unconfirmed and the loop requests the plan once the task has its
// issue; the error returns too. An approval a stopped daemon left
// interrupted is ErrLadoRuleProposalDecided unless approval.Retry is set,
// which files the issue anew.
func (s *Service) approveIssue(ctx context.Context, p domain.LadoRuleProposal, approval domain.LadoRuleProposalApproval) (domain.LadoRuleProposal, error) {
	interrupted := p.State == domain.LadoRuleProposalApproved && p.FilingState == domain.LadoRuleFilingInterrupted
	switch {
	case interrupted && !approval.Retry:
		return domain.LadoRuleProposal{}, errors.Errorf("%w: the approval of %s was interrupted; retry or reject it", domain.ErrLadoRuleProposalDecided, p.ID)
	case !interrupted && p.State != domain.LadoRuleProposalPending:
		return domain.LadoRuleProposal{}, errors.Errorf("%w: %s is %s", domain.ErrLadoRuleProposalDecided, p.ID, p.State)
	case s.deps.Tasks == nil:
		return domain.LadoRuleProposal{}, apierr.Unavailable("LADO_RULE_ISSUE_UNAVAILABLE", "LADO cannot file issues here")
	}
	in := domain.LadoRuleIssueInput{ProjectID: p.ProjectID, Language: s.language(ctx), Proposal: p}
	if edit := approval.Issue; edit != nil {
		in.Title, in.Body, in.Repository = edit.Title, edit.Body, strings.TrimSpace(edit.Repository)
		if edit.ProjectID != "" {
			in.ProjectID = edit.ProjectID
		}
	}
	var ok bool
	var err error
	if interrupted {
		ok, err = s.deps.Store.SetLadoRuleProposalFiling(ctx, p.ID, domain.LadoRuleFilingInterrupted, domain.LadoRuleFilingFiling, "", "")
	} else {
		ok, err = s.deps.Store.DecideLadoRuleProposalFiling(ctx, domain.LadoRuleProposalFilingDecision{
			ID: p.ID, From: domain.LadoRuleProposalPending, FromFiling: domain.LadoRuleFilingNone,
			To: domain.LadoRuleProposalApproved, Filing: domain.LadoRuleFilingFiling,
			Actor: actorDeveloper, At: s.now(),
		})
	}
	if err != nil {
		return domain.LadoRuleProposal{}, errors.Errorf("approve the rule proposal %s: %w", p.ID, err)
	}
	if !ok {
		return domain.LadoRuleProposal{}, errors.Errorf("%w: %s moved meanwhile", domain.ErrLadoRuleProposalDecided, p.ID)
	}
	return s.fileIssue(ctx, p, in, interrupted)
}

// fileIssue has the task service file the issue of a proposal that is
// approved and filing. A retry that made nothing goes back to interrupted;
// a first approval goes back to pending.
func (s *Service) fileIssue(ctx context.Context, p domain.LadoRuleProposal, in domain.LadoRuleIssueInput, retrying bool) (domain.LadoRuleProposal, error) {
	task, err := s.deps.Tasks.CreateFromRuleProposal(ctx, in)
	// The issue may exist now: what follows is stored even when the request
	// ends.
	saveCtx := context.WithoutCancel(ctx)
	if task.ID == "" {
		if err == nil {
			err = errors.New("the task service made no task")
		}
		return domain.LadoRuleProposal{}, s.undoIssue(saveCtx, p, retrying, err)
	}
	if linkErr := s.linkIssueTask(saveCtx, p, task); linkErr != nil {
		return domain.LadoRuleProposal{}, errors.Join(err, linkErr)
	}
	stored, readErr := s.read(saveCtx, p.ID)
	if readErr != nil {
		return domain.LadoRuleProposal{}, errors.Join(err, readErr)
	}
	return stored, err
}

// undoIssue takes back an approval that made nothing and returns cause.
func (s *Service) undoIssue(ctx context.Context, p domain.LadoRuleProposal, retrying bool, cause error) error {
	var err error
	if retrying {
		_, err = s.deps.Store.SetLadoRuleProposalFiling(ctx, p.ID, domain.LadoRuleFilingFiling, domain.LadoRuleFilingInterrupted, "", "")
	} else {
		_, err = s.deps.Store.DecideLadoRuleProposalFiling(ctx, domain.LadoRuleProposalFilingDecision{
			ID: p.ID, From: domain.LadoRuleProposalApproved, FromFiling: domain.LadoRuleFilingFiling,
			To: domain.LadoRuleProposalPending, Filing: domain.LadoRuleFilingNone,
			Actor: actorLADO, At: s.now(),
		})
	}
	if err != nil {
		return errors.Join(cause, errors.Errorf("take back the approval of %s: %w", p.ID, err))
	}
	return cause
}

// linkIssueTask stores the task of a filing proposal: filed when the task
// has its issue, which also requests the plan, else unconfirmed.
func (s *Service) linkIssueTask(ctx context.Context, p domain.LadoRuleProposal, task domain.LadoTask) error {
	to := domain.LadoRuleFilingUnconfirmed
	if task.IssueRef != "" {
		to = domain.LadoRuleFilingFiled
	}
	ok, err := s.deps.Store.SetLadoRuleProposalFiling(ctx, p.ID, domain.LadoRuleFilingFiling, to, task.ID, string(task.IssueRef))
	if err != nil {
		return errors.Errorf("store the task of the rule proposal %s: %w", p.ID, err)
	}
	if !ok || to != domain.LadoRuleFilingFiled {
		return nil
	}
	p.State, p.FilingState, p.TaskID, p.IssueRef = domain.LadoRuleProposalApproved, to, task.ID, string(task.IssueRef)
	s.requestPlan(ctx, p, task)
	return nil
}

// rejectIssue closes a pending issue proposal, or an approval a stopped
// daemon left interrupted, with the developer's reason. The proposal keeps
// its key, so a later run does not propose it again.
func (s *Service) rejectIssue(ctx context.Context, p domain.LadoRuleProposal, reason string) (domain.LadoRuleProposal, error) {
	pending := p.State == domain.LadoRuleProposalPending
	interrupted := p.State == domain.LadoRuleProposalApproved && p.FilingState == domain.LadoRuleFilingInterrupted
	if !pending && !interrupted {
		return domain.LadoRuleProposal{}, errors.Errorf("%w: %s is %s", domain.ErrLadoRuleProposalDecided, p.ID, p.State)
	}
	ok, err := s.deps.Store.DecideLadoRuleProposalFiling(ctx, domain.LadoRuleProposalFilingDecision{
		ID: p.ID, From: p.State, FromFiling: p.FilingState,
		To: domain.LadoRuleProposalRejected, Filing: domain.LadoRuleFilingNone,
		Actor: actorDeveloper, Reason: reason, At: s.now(),
	})
	if err != nil {
		return domain.LadoRuleProposal{}, errors.Errorf("reject the rule proposal %s: %w", p.ID, err)
	}
	if !ok {
		return domain.LadoRuleProposal{}, errors.Errorf("%w: %s moved meanwhile", domain.ErrLadoRuleProposalDecided, p.ID)
	}
	return s.read(ctx, p.ID)
}

// requestPlan requests the plan of a filed proposal's task once. A plan
// request the task already has (the developer asked first) is recorded
// without a call. A failed request keeps its error for the next look, up to
// LadoSkillProposalPlanAttemptsMax calls.
func (s *Service) requestPlan(ctx context.Context, p domain.LadoRuleProposal, task domain.LadoTask) {
	if task.IssueRef == "" || !openIssueTask(task) || p.PlanRequestedAt != nil || p.PlanAttempts >= domain.LadoSkillProposalPlanAttemptsMax {
		return
	}
	if task.Plan.Request.ID != "" {
		at := task.Plan.Request.RequestedAt
		if at.IsZero() {
			at = s.now()
		}
		if err := s.deps.Store.SetLadoRuleProposalPlan(ctx, p.ID, at.UTC(), p.PlanAttempts, ""); err != nil {
			s.deps.Log.Warn("lado rule proposals: record the plan request", "proposal", p.ID, "err", err)
		}
		return
	}
	attempts := p.PlanAttempts + 1
	if _, err := s.deps.Tasks.RequestPlan(ctx, ladotask.PlanRequestInput{TaskID: task.ID}); err != nil {
		s.deps.Log.Warn("lado rule proposals: request the plan", "proposal", p.ID, "task", task.ID, "attempt", attempts, "err", err)
		if err := s.deps.Store.SetLadoRuleProposalPlan(ctx, p.ID, time.Time{}, attempts, domain.ClipLadoRuleText(err.Error(), maxRunErrorLen)); err != nil {
			s.deps.Log.Warn("lado rule proposals: record the failed plan request", "proposal", p.ID, "err", err)
		}
		return
	}
	if err := s.deps.Store.SetLadoRuleProposalPlan(ctx, p.ID, s.now(), attempts, ""); err != nil {
		s.deps.Log.Warn("lado rule proposals: record the plan request", "proposal", p.ID, "err", err)
	}
}

// openIssueTask reports whether a task can still get a plan.
func openIssueTask(t domain.LadoTask) bool {
	return t.CancelledAt.IsZero() && t.Issue.State != domain.IssueDone && t.Issue.State != domain.IssueCancelled
}
