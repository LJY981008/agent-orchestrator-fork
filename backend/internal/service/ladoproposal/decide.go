package ladoproposal

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopolicy"
)

const (
	// actorDeveloper is the actor of a decision the app sends, as the rule
	// service records an unverified caller.
	actorDeveloper = "api"
	// staleReason is the decision reason of a retire proposal closed as stale.
	staleReason = "the target rule changed after the proposal was made"
	// needsRejudgeCode refuses the approval of a proposal made before
	// failure cases.
	needsRejudgeCode = "LADO_RULE_PROPOSAL_NEEDS_REJUDGE"
)

// Approve approves a pending proposal. An add proposal creates its prompt
// rule through the rule service, with the developer's changes: in the
// project scope it is forced on for that project and off at Global, in the
// global scope it is on at Global. A retire proposal archives its target
// rule. An issue proposal files its issue (approveIssue). The rule service's
// errors come back as they are. A retire proposal whose target rule changed
// is closed as stale and refused with ErrLadoRuleProposalStale; a proposal
// no longer pending is refused with ErrLadoRuleProposalDecided; an add
// proposal made before failure cases, which waits to be judged again, is
// refused with LADO_RULE_PROPOSAL_NEEDS_REJUDGE.
//
// An approval that failed after the rule changed is safe to retry: an add
// proposal's rule has the id LadoRuleProposalRuleID, which Create returns as
// it is, and a retire proposal whose target the rule service last archived
// for this proposal is approved without archiving again.
func (s *Service) Approve(ctx context.Context, id domain.LadoRuleProposalID, approval domain.LadoRuleProposalApproval) (domain.LadoRuleProposal, error) {
	if err := approval.Validate(); err != nil {
		return domain.LadoRuleProposal{}, err
	}
	s.decideMu.Lock()
	defer s.decideMu.Unlock()
	p, err := s.read(ctx, id)
	if err != nil {
		return domain.LadoRuleProposal{}, err
	}
	if p.Kind == domain.LadoRuleProposalIssue {
		return s.approveIssue(ctx, p, approval)
	}
	if p.State != domain.LadoRuleProposalPending {
		return domain.LadoRuleProposal{}, errors.Errorf("%w: %s is %s", domain.ErrLadoRuleProposalDecided, id, p.State)
	}
	if p.NeedsRejudge() {
		return domain.LadoRuleProposal{}, apierr.Conflict(needsRejudgeCode, "The rule proposal has no failure case yet; the next run judges it again", nil)
	}
	switch p.Kind {
	case domain.LadoRuleProposalAdd:
		return s.approveAdd(ctx, p, approval)
	case domain.LadoRuleProposalRetire:
		return s.approveRetire(ctx, p)
	}
	return domain.LadoRuleProposal{}, errors.Errorf("%w: proposal %s has the kind %q", domain.ErrLadoRuleProposalInvalid, p.ID, p.Kind)
}

// Reject rejects a pending proposal, or an issue proposal whose approval a
// stopped daemon left interrupted, with the developer's reason, at most
// LadoRuleDecisionReasonMax characters. A later run does not propose its key
// again.
func (s *Service) Reject(ctx context.Context, id domain.LadoRuleProposalID, reason string) (domain.LadoRuleProposal, error) {
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > domain.LadoRuleDecisionReasonMax {
		return domain.LadoRuleProposal{}, errors.Errorf("%w: the reason is longer than %d characters",
			domain.ErrLadoRuleProposalInvalid, domain.LadoRuleDecisionReasonMax)
	}
	s.decideMu.Lock()
	defer s.decideMu.Unlock()
	p, err := s.read(ctx, id)
	if err != nil {
		return domain.LadoRuleProposal{}, err
	}
	if p.Kind == domain.LadoRuleProposalIssue {
		return s.rejectIssue(ctx, p, reason)
	}
	if p.State != domain.LadoRuleProposalPending {
		return domain.LadoRuleProposal{}, errors.Errorf("%w: %s is %s", domain.ErrLadoRuleProposalDecided, id, p.State)
	}
	return s.transition(ctx, domain.LadoRuleProposalTransition{
		ID: id, To: domain.LadoRuleProposalRejected, Actor: actorDeveloper, Reason: reason,
	}, nil)
}

// read reads a proposal.
func (s *Service) read(ctx context.Context, id domain.LadoRuleProposalID) (domain.LadoRuleProposal, error) {
	p, err := s.deps.Store.LadoRuleProposal(ctx, id)
	if err != nil {
		return domain.LadoRuleProposal{}, errors.Errorf("read the rule proposal %s: %w", id, err)
	}
	return p, nil
}

// transition moves a pending proposal with an audit payload of the given
// fields, or the store's default payload when there are none.
func (s *Service) transition(ctx context.Context, t domain.LadoRuleProposalTransition, payload map[string]any) (domain.LadoRuleProposal, error) {
	t.At = s.now()
	if payload != nil {
		payload["state"], payload["ruleId"], payload["reason"] = t.To, t.RuleID, t.Reason
		data, err := json.Marshal(payload)
		if err != nil {
			return domain.LadoRuleProposal{}, errors.Errorf("encode the audit payload of rule proposal %s: %w", t.ID, err)
		}
		t.Payload = data
	}
	p, err := s.deps.Store.TransitionLadoRuleProposal(ctx, t)
	if err != nil {
		return domain.LadoRuleProposal{}, errors.Errorf("move the rule proposal %s to %s: %w", t.ID, t.To, err)
	}
	return p, nil
}

// approveAdd creates the add proposal's rule and records the approval.
func (s *Service) approveAdd(ctx context.Context, p domain.LadoRuleProposal, approval domain.LadoRuleProposalApproval) (domain.LadoRuleProposal, error) {
	in, edited, err := addInput(p, approval)
	if err != nil {
		return domain.LadoRuleProposal{}, err
	}
	result, err := s.deps.Rules.Create(ctx, in)
	if err != nil {
		return domain.LadoRuleProposal{}, err
	}
	return s.transition(ctx, domain.LadoRuleProposalTransition{
		ID: p.ID, To: domain.LadoRuleProposalApproved, Actor: actorDeveloper, RuleID: result.Rule.Rule.ID,
	}, map[string]any{"scope": in.Scope, "scopeId": in.ScopeID, "edited": edited})
}

// addInput is the rule an add proposal's approval creates: the proposal's
// texts with the developer's changes, in the scope the developer chose or
// the proposal's. edited lists the fields the developer changed.
func addInput(p domain.LadoRuleProposal, approval domain.LadoRuleProposalApproval) (ladopolicy.CreateInput, []string, error) {
	in := ladopolicy.CreateInput{
		Name:        p.Name,
		Category:    p.Category,
		Instruction: p.Instruction,
		RuleID:      domain.LadoRuleProposalRuleID(p.ID),
		ProposalID:  string(p.ID),
	}
	edited := []string{}
	edit := func(field string, value *string, into *string) {
		if value == nil {
			return
		}
		if v := strings.TrimSpace(*value); v != *into {
			*into = v
			edited = append(edited, field)
		}
	}
	edit("name", approval.Name, &in.Name)
	edit("category", approval.Category, &in.Category)
	edit("instruction", approval.Instruction, &in.Instruction)
	switch {
	case strings.TrimSpace(in.Name) == "" || utf8.RuneCountInString(in.Name) > domain.LadoRuleProposalNameMax:
		return in, nil, errors.Errorf("%w: the name is empty or longer than %d characters", domain.ErrLadoRuleProposalInvalid, domain.LadoRuleProposalNameMax)
	case utf8.RuneCountInString(in.Category) > domain.LadoRuleProposalCategoryMax:
		return in, nil, errors.Errorf("%w: the category is longer than %d characters", domain.ErrLadoRuleProposalInvalid, domain.LadoRuleProposalCategoryMax)
	case strings.TrimSpace(in.Instruction) == "" || utf8.RuneCountInString(in.Instruction) > domain.LadoRuleProposalInstructionMax:
		return in, nil, errors.Errorf("%w: the instruction is empty or longer than %d characters", domain.ErrLadoRuleProposalInvalid, domain.LadoRuleProposalInstructionMax)
	}
	scope := approval.Scope
	if scope == "" {
		scope = p.Scope
	}
	if scope != p.Scope {
		edited = append(edited, "scope")
	}
	switch scope {
	case domain.LadoScopeGlobal:
		in.Scope, in.On = domain.LadoScopeGlobal, true
	case domain.LadoScopeProject:
		in.Scope, in.ScopeID = domain.LadoScopeProject, p.ScopeID
		if in.ScopeID == "" || p.Scope != domain.LadoScopeProject {
			in.ScopeID = string(p.ProjectID)
		}
	default:
		return in, nil, errors.Errorf("%w: scope %q is neither project nor global", domain.ErrLadoRuleProposalInvalid, scope)
	}
	return in, edited, nil
}

// retireState is where a pending retire proposal's target rule stands.
type retireState int

const (
	// retireOpen: the target is active at the proposal's version.
	retireOpen retireState = iota
	// retireDone: the rule service archived the target for this proposal,
	// and only the approval was not recorded.
	retireDone
	// retireStale: the target is gone, archived for another reason, or at
	// another version.
	retireStale
)

// retireTarget tells where a pending retire proposal's target stands.
func (s *Service) retireTarget(ctx context.Context, p domain.LadoRuleProposal, rules map[domain.LadoRuleID]domain.LadoRule) (retireState, error) {
	rule, ok := rules[p.TargetRuleID]
	switch {
	case !ok:
		return retireStale, nil
	case !rule.ArchivedAt.IsZero():
		last, err := s.deps.Rules.LastProposalID(ctx, rule.ID)
		if err != nil {
			return retireOpen, errors.Errorf("read the last proposal of rule %s: %w", rule.ID, err)
		}
		if last == string(p.ID) {
			return retireDone, nil
		}
		return retireStale, nil
	case rule.Version.Number != p.TargetVersion:
		return retireStale, nil
	}
	return retireOpen, nil
}

// allRules reads every rule, archived ones too, by id.
func (s *Service) allRules(ctx context.Context) (map[domain.LadoRuleID]domain.LadoRule, error) {
	views, err := s.deps.Rules.List(ctx, true)
	if err != nil {
		return nil, errors.Errorf("list the rules: %w", err)
	}
	rules := make(map[domain.LadoRuleID]domain.LadoRule, len(views))
	for _, v := range views {
		rules[v.Rule.ID] = v.Rule
	}
	return rules, nil
}

// approveRetire archives a retire proposal's target and records the
// approval, or closes the proposal as stale when the target changed.
func (s *Service) approveRetire(ctx context.Context, p domain.LadoRuleProposal) (domain.LadoRuleProposal, error) {
	rules, err := s.allRules(ctx)
	if err != nil {
		return domain.LadoRuleProposal{}, err
	}
	state, err := s.retireTarget(ctx, p, rules)
	if err != nil {
		return domain.LadoRuleProposal{}, err
	}
	switch state {
	case retireStale:
		if _, err := s.closeStale(ctx, p); err != nil {
			return domain.LadoRuleProposal{}, err
		}
		return domain.LadoRuleProposal{}, errors.Errorf("%w: rule %s is no longer at version %d", domain.ErrLadoRuleProposalStale, p.TargetRuleID, p.TargetVersion)
	case retireOpen:
		archived := true
		if _, err := s.deps.Rules.Update(ctx, p.TargetRuleID, ladopolicy.UpdateInput{
			BaseVersion: p.TargetVersion,
			Archived:    &archived,
			Reason:      "rule proposal " + string(p.ID),
			ProposalID:  string(p.ID),
		}); err != nil {
			return domain.LadoRuleProposal{}, err
		}
	}
	return s.approveRetired(ctx, p, actorDeveloper)
}

// approveRetired records the approval of a retire proposal whose target is
// archived.
func (s *Service) approveRetired(ctx context.Context, p domain.LadoRuleProposal, actor string) (domain.LadoRuleProposal, error) {
	return s.transition(ctx, domain.LadoRuleProposalTransition{
		ID: p.ID, To: domain.LadoRuleProposalApproved, Actor: actor, RuleID: p.TargetRuleID,
	}, map[string]any{"targetVersion": p.TargetVersion})
}

// closeStale closes a retire proposal whose target changed.
func (s *Service) closeStale(ctx context.Context, p domain.LadoRuleProposal) (domain.LadoRuleProposal, error) {
	return s.transition(ctx, domain.LadoRuleProposalTransition{
		ID: p.ID, To: domain.LadoRuleProposalStale, Actor: actorLADO, Reason: staleReason,
	}, map[string]any{"targetRuleId": p.TargetRuleID, "targetVersion": p.TargetVersion})
}
