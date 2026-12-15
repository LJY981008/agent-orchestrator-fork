package ladoproposal

import (
	"context"
	"slices"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// retireCandidate reports whether a rule may be proposed for retirement at
// all: an active rule the developer made, not a plan worker role's.
func retireCandidate(rule domain.LadoRule) bool {
	return !rule.Builtin && !rule.Protected && rule.ArchivedAt.IsZero() &&
		!rule.Version.Content.Has(domain.LadoEnforcementPlanRole)
}

// lastNeeded is the latest of a rule's active version, the last run that
// saw signals about it, and when the runs were first turned on: a rule is
// a retire candidate once retireAfterDays passed since.
func lastNeeded(rule domain.LadoRule, hit domain.LadoRuleHit, enabledAt time.Time) time.Time {
	last := rule.Version.CreatedAt
	for _, t := range []time.Time{hit.LastHitAt, enabledAt} {
		if t.After(last) {
			last = t
		}
	}
	return last
}

// proposeRetires makes a global retire proposal, with no agent call, for
// each user rule whose lastNeeded is older than settings.RetireAfterDays. A
// rule version that has a pending or rejected retire proposal is skipped,
// so a rejection holds until the rule changes. It returns how many it made.
// Runs that were never turned on make none.
func (s *Service) proposeRetires(ctx context.Context, settings domain.LadoRuleProposalSettings) (int, error) {
	if settings.EnabledAt == nil {
		return 0, nil
	}
	views, err := s.deps.Rules.List(ctx, false)
	if err != nil {
		return 0, errors.Errorf("list the rules: %w", err)
	}
	hits, err := s.deps.Store.LadoRuleProposalHits(ctx)
	if err != nil {
		return 0, errors.Errorf("read the rule hits: %w", err)
	}
	held, err := s.heldRetireKeys(ctx)
	if err != nil {
		return 0, err
	}
	now := s.now()
	cutoff := now.Add(-time.Duration(settings.RetireAfterDays) * 24 * time.Hour)
	made := 0
	for _, v := range views {
		rule := v.Rule
		if !retireCandidate(rule) || lastNeeded(rule, hits[rule.ID], *settings.EnabledAt).After(cutoff) {
			continue
		}
		key := domain.LadoRuleRetireKey(rule.ID, rule.Version.Number)
		if held[key] {
			continue
		}
		content := rule.Version.Content
		_, err := s.deps.Store.InsertLadoRuleProposal(ctx, domain.LadoRuleProposal{
			Kind:          domain.LadoRuleProposalRetire,
			State:         domain.LadoRuleProposalPending,
			Key:           key,
			Scope:         domain.LadoScopeGlobal,
			Name:          domain.ClipLadoRuleText(content.Name, domain.LadoRuleProposalNameMax),
			Category:      domain.ClipLadoRuleText(content.Category, domain.LadoRuleProposalCategoryMax),
			Instruction:   domain.ClipLadoRuleText(content.Instruction, domain.LadoRuleProposalInstructionMax),
			Enforcement:   domain.LadoEnforcementPrompt,
			TargetRuleID:  rule.ID,
			TargetVersion: rule.Version.Number,
			Evidence:      []domain.LadoRuleEvidence{},
			Critiques:     []domain.LadoRuleCritique{},
			RelatedRules:  []domain.LadoRuleID{},
			CreatedAt:     now,
		}, domain.LadoAuditEvent{At: now, Actor: actorLADO})
		switch {
		case errors.Is(err, domain.ErrLadoRuleProposalDuplicateKey):
			// An older proposal past the list's limit holds the key.
			continue
		case err != nil:
			return made, errors.Errorf("store the retire proposal of rule %s: %w", rule.ID, err)
		}
		made++
	}
	return made, nil
}

// heldRetireKeys are the keys of the pending and rejected retire proposals.
func (s *Service) heldRetireKeys(ctx context.Context) (map[string]bool, error) {
	held := map[string]bool{}
	for _, state := range []domain.LadoRuleProposalState{domain.LadoRuleProposalPending, domain.LadoRuleProposalRejected} {
		proposals, err := s.deps.Store.ListLadoRuleProposals(ctx, domain.LadoRuleProposalFilter{State: state, All: true})
		if err != nil {
			return nil, errors.Errorf("list the %s rule proposals: %w", state, err)
		}
		for _, p := range proposals {
			if p.Kind == domain.LadoRuleProposalRetire {
				held[p.Key] = true
			}
		}
	}
	return held, nil
}

// settleRetires closes each pending retire proposal whose target changed:
// as approved when the rule service last archived the target for it (its
// approval failed after the archive), and as stale otherwise. It returns
// how many it closed.
func (s *Service) settleRetires(ctx context.Context) (int, error) {
	s.decideMu.Lock()
	defer s.decideMu.Unlock()
	proposals, err := s.deps.Store.ListLadoRuleProposals(ctx, domain.LadoRuleProposalFilter{State: domain.LadoRuleProposalPending, All: true})
	if err != nil {
		return 0, errors.Errorf("list the pending rule proposals: %w", err)
	}
	proposals = slices.DeleteFunc(proposals, func(p domain.LadoRuleProposal) bool {
		return p.Kind != domain.LadoRuleProposalRetire
	})
	if len(proposals) == 0 {
		return 0, nil
	}
	rules, err := s.allRules(ctx)
	if err != nil {
		return 0, err
	}
	closed := 0
	for _, p := range proposals {
		state, err := s.retireTarget(ctx, p, rules)
		if err != nil {
			return closed, err
		}
		switch state {
		case retireOpen:
			continue
		case retireDone:
			_, err = s.approveRetired(ctx, p, actorLADO)
		case retireStale:
			_, err = s.closeStale(ctx, p)
		}
		if err != nil {
			return closed, err
		}
		closed++
	}
	return closed, nil
}
