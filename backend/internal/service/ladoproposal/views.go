package ladoproposal

import (
	"context"
	"slices"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopolicy"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// List returns the proposals the filter matches, newest first, as the app
// shows them. A pending add proposal carries what approving it would reach
// in the project scope and in the global scope, from two dry runs of the
// rule service; a pending retire proposal carries its archive's reach as
// ImpactGlobal. A retire proposal of any state carries its target rule as
// it is now and when signals about it were last seen. A dry run the rule
// service refuses, such as for a project that was archived, leaves its
// impact out and does not fail the list. All dry runs of one list share an
// impact memo, so the rule service reads the projects and the tasks once
// per list rather than once per dry run (issue #173). A pending or
// interrupted issue proposal carries the issue it would file, and any
// proposal carries the closed issue proposal of its key it recurs.
func (s *Service) List(ctx context.Context, filter domain.LadoRuleProposalFilter) ([]domain.LadoRuleProposalView, error) {
	proposals, err := s.deps.Store.ListLadoRuleProposals(ctx, filter)
	if err != nil {
		return nil, errors.Errorf("list the rule proposals: %w", err)
	}
	var (
		rules map[domain.LadoRuleID]domain.LadoRule
		hits  map[domain.LadoRuleID]domain.LadoRuleHit
	)
	for _, p := range proposals {
		if p.Kind == domain.LadoRuleProposalRetire && rules == nil {
			if rules, err = s.allRules(ctx); err != nil {
				return nil, err
			}
			if hits, err = s.deps.Store.LadoRuleProposalHits(ctx); err != nil {
				return nil, errors.Errorf("read the rule hits: %w", err)
			}
		}
	}
	closed, err := s.closedIssues(ctx, proposals)
	if err != nil {
		return nil, err
	}
	var lang domain.LadoResponseLanguage
	for _, p := range proposals {
		if p.Kind == domain.LadoRuleProposalIssue {
			lang = s.language(ctx)
			break
		}
	}
	memo := ladopolicy.NewImpactMemo()
	views := make([]domain.LadoRuleProposalView, 0, len(proposals))
	for _, p := range proposals {
		view := domain.LadoRuleProposalView{LadoRuleProposal: p, RecurrenceOf: recurrenceOf(p, closed)}
		switch p.Kind {
		case domain.LadoRuleProposalIssue:
			if p.State == domain.LadoRuleProposalPending || p.FilingState == domain.LadoRuleFilingInterrupted {
				draft := ladotask.RuleProposalIssueDraft(lang, p)
				view.IssueDraft = &draft
			}
		case domain.LadoRuleProposalAdd:
			if p.State == domain.LadoRuleProposalPending {
				view.ImpactProject = s.addImpact(ctx, p, domain.LadoScopeProject, memo)
				view.ImpactGlobal = s.addImpact(ctx, p, domain.LadoScopeGlobal, memo)
			}
		case domain.LadoRuleProposalRetire:
			if rule, ok := rules[p.TargetRuleID]; ok {
				view.TargetCurrentVersion = rule.Version.Number
				view.TargetName = rule.Version.Content.Name
				view.TargetInstruction = rule.Version.Content.Instruction
			}
			if hit, ok := hits[p.TargetRuleID]; ok && !hit.LastHitAt.IsZero() {
				at := hit.LastHitAt
				view.TargetLastHitAt = &at
			}
			if p.State == domain.LadoRuleProposalPending {
				view.ImpactGlobal = s.retireImpact(ctx, p, memo)
			}
		}
		views = append(views, view)
	}
	return views, nil
}

// closedIssues are the approved issue proposals whose task ended, when one
// of proposals may recur one of them.
func (s *Service) closedIssues(ctx context.Context, proposals []domain.LadoRuleProposal) ([]domain.LadoRuleProposal, error) {
	if !slices.ContainsFunc(proposals, func(p domain.LadoRuleProposal) bool { return p.ClosedAt == nil }) {
		return nil, nil
	}
	approved, err := s.deps.Store.ListLadoRuleProposals(ctx, domain.LadoRuleProposalFilter{State: domain.LadoRuleProposalApproved, All: true})
	if err != nil {
		return nil, errors.Errorf("list the approved rule proposals: %w", err)
	}
	var out []domain.LadoRuleProposal
	for _, p := range approved {
		if p.Kind == domain.LadoRuleProposalIssue && p.ClosedAt != nil {
			out = append(out, p)
		}
	}
	return out, nil
}

// recurrenceOf is the issue proposal of the same project and key whose task
// ended last before p was made: the failure came back after it was stopped.
func recurrenceOf(p domain.LadoRuleProposal, closed []domain.LadoRuleProposal) domain.LadoRuleProposalID {
	var last *domain.LadoRuleProposal
	for i := range closed {
		c := &closed[i]
		if c.ID == p.ID || c.ProjectID != p.ProjectID || c.Key != p.Key || c.Key == "" || c.ClosedAt.After(p.CreatedAt) {
			continue
		}
		if last == nil || c.ClosedAt.After(*last.ClosedAt) {
			last = c
		}
	}
	if last == nil {
		return ""
	}
	return last.ID
}

// addImpact is what approving an add proposal unchanged in scope would reach,
// or nil when the rule service refuses the dry run. The dry run reads its
// impact through memo, the list's.
func (s *Service) addImpact(ctx context.Context, p domain.LadoRuleProposal, scope domain.LadoRuleScope, memo *ladopolicy.ImpactMemo) *domain.LadoRuleProposalImpact {
	in, _, err := addInput(p, domain.LadoRuleProposalApproval{Scope: scope})
	if err != nil {
		s.deps.Log.Warn("lado rule proposal impact", "proposal", p.ID, "scope", scope, "err", err)
		return nil
	}
	// A dry run without the rule id: the rule a retried approval made would
	// return without its impact.
	in.RuleID, in.DryRun, in.ImpactMemo = "", true, memo
	result, err := s.deps.Rules.Create(ctx, in)
	if err != nil {
		s.deps.Log.Warn("lado rule proposal impact", "proposal", p.ID, "scope", scope, "err", err)
		return nil
	}
	return impactOf(result.Impact)
}

// retireImpact is what approving a retire proposal would reach, or nil when
// the rule service refuses the dry run, as it does for a target that changed.
// The dry run reads its impact through memo, the list's.
func (s *Service) retireImpact(ctx context.Context, p domain.LadoRuleProposal, memo *ladopolicy.ImpactMemo) *domain.LadoRuleProposalImpact {
	archived := true
	result, err := s.deps.Rules.Update(ctx, p.TargetRuleID, ladopolicy.UpdateInput{
		BaseVersion: p.TargetVersion, Archived: &archived, DryRun: true, ImpactMemo: memo,
	})
	if err != nil {
		s.deps.Log.Debug("lado rule proposal impact", "proposal", p.ID, "err", err)
		return nil
	}
	return impactOf(result.Impact)
}

func impactOf(impact ladopolicy.Impact) *domain.LadoRuleProposalImpact {
	out := &domain.LadoRuleProposalImpact{
		Projects: make([]domain.LadoRuleImpactProject, 0, len(impact.Projects)),
		Tasks:    make([]domain.LadoRuleImpactTask, 0, len(impact.Tasks)),
	}
	for _, p := range impact.Projects {
		out.Projects = append(out.Projects, domain.LadoRuleImpactProject{ID: p.ID, Name: p.Name})
	}
	for _, t := range impact.Tasks {
		out.Tasks = append(out.Tasks, domain.LadoRuleImpactTask{ID: t.ID, ProjectID: t.ProjectID, Title: t.Title, IssueRef: t.IssueRef})
	}
	return out
}
