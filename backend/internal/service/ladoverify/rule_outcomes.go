package ladoverify

// LADO fork (#124, docs/LJY-PRD/HARNESS.md §6): the operation of a rule's
// validator. The rule snapshot pins each rule as observe or enforce. An
// observe commit message rule does not block: its fail or confirmation
// turns into info rule_observed, which keeps the code it would have had.
// An enforce rule blocks as before, until LADO asked the worker to fix the
// same item on LadoRuleBlockLimit earlier heads of the same execution and
// PR: then the fail turns into confirm rule_block_limit, the developer
// decides it at the integration approval, and the worker is told once per
// head to leave it. A protected rule is always enforced and has no limit.
//
// Either way the loop records the verdict the validator gave in
// lado_rule_outcomes, one row per rule, execution, PR, head and item, and
// removes the row when the head's verdict passes. The loop recomputes a
// head every 15 seconds, so it remembers the rows it wrote and writes again
// only when a verdict changes; the store's upsert changes nothing either
// for the same verdict. A row that cannot be written is logged: the record,
// its hash and the integration approval do not depend on it.

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopolicy"
)

// notifiedRuleBlockLimit is the Notified entry of the one message per head
// that tells the worker LADO handed a blocking item to the developer.
const notifiedRuleBlockLimit = "rule_block_limit"

// ruleOutcomeSummaryMax is the most bytes of a rule outcome's summary.
const ruleOutcomeSummaryMax = 1000

// validatorRule is the rule behind a validator in the execution's snapshot.
// id and versionID are empty for a snapshot without the rule (one older
// than lado-policy/3 keeps no validators at all): such a validator still
// follows its operation, but nothing is recorded and no limit applies.
type validatorRule struct {
	id        domain.LadoRuleID
	versionID domain.LadoRuleVersionID
	protected bool
	operation domain.LadoRuleOperation
}

// recorded reports whether the loop records the rule's outcomes.
func (r validatorRule) recorded() bool {
	return r.id != "" && r.versionID != ""
}

// snapshotValidatorRule finds the validator's rule among the snapshot's
// rules. The rule is observe when the validator or the rule says so and it
// is not protected; else it is enforced.
func snapshotValidatorRule(validator ladopolicy.SnapshotValidator, rules []ladopolicy.SnapshotRule) validatorRule {
	rule := validatorRule{id: validator.RuleID, operation: domain.LadoRuleEnforce}
	observe := validator.Operation == domain.LadoRuleObserve
	if i := slices.IndexFunc(rules, func(r ladopolicy.SnapshotRule) bool { return r.RuleID == validator.RuleID }); i >= 0 {
		rule.versionID, rule.protected = rules[i].VersionID, rules[i].Protected
		observe = observe || rules[i].Operation == domain.LadoRuleObserve
	}
	if observe && !rule.protected {
		rule.operation = domain.LadoRuleObserve
	}
	return rule
}

// applyRuleOperation records the commit message validator's verdict on the
// head and returns item as the rule's operation shapes it. A wait changes
// nothing; a pass or info removes the head's row.
func (s *Service) applyRuleOperation(ctx context.Context, in headInputs, item domain.LadoVerifyItem) domain.LadoVerifyItem {
	if in.validators.commitLocale == nil {
		return item
	}
	rule := in.validators.commitLocaleRule
	switch item.Outcome {
	case domain.LadoVerifyFail, domain.LadoVerifyConfirm:
	case domain.LadoVerifyPass, domain.LadoVerifyInfo:
		s.clearRuleOutcome(ctx, in, rule, item.Kind)
		return item
	default:
		return item
	}
	s.recordRuleOutcome(ctx, in, rule, item)
	if rule.operation == domain.LadoRuleObserve {
		return s.reshapeCommitItem(in, item, domain.LadoVerifyInfo, domain.LadoCodeRuleObserved, func(d *domain.LadoCommitMessagesDetails) {
			d.Observed = item.Code
		})
	}
	if rule.protected || !rule.recorded() || item.Outcome != domain.LadoVerifyFail {
		return item
	}
	blocked, err := s.deps.Store.CountLadoRuleEnforceFailHeads(ctx, rule.id, string(in.exec.SessionID), in.exec.PR.URL, in.head)
	if err != nil {
		// The item blocks as it is; the next pass reads again.
		s.deps.Log.Warn("LADO could not count the heads a rule blocked", "session", in.exec.SessionID, "head", in.head,
			"rule", rule.id, "err", err)
		return item
	}
	if blocked < domain.LadoRuleBlockLimit {
		return item
	}
	return s.reshapeCommitItem(in, item, domain.LadoVerifyConfirm, domain.LadoCodeRuleBlockLimit, func(d *domain.LadoCommitMessagesDetails) {
		d.BlockLimit = domain.LadoRuleBlockLimit
	})
}

// reshapeCommitItem is the commit_messages item with outcome and code and
// its details changed by change. An item whose details cannot be read stays
// as it is.
func (s *Service) reshapeCommitItem(in headInputs, item domain.LadoVerifyItem, outcome domain.LadoVerifyOutcome, code string,
	change func(*domain.LadoCommitMessagesDetails)) domain.LadoVerifyItem {
	var details domain.LadoCommitMessagesDetails
	if err := json.Unmarshal(item.Details, &details); err != nil {
		s.deps.Log.Warn("LADO could not read the commit message details to apply the rule's operation", "session", in.exec.SessionID,
			"head", in.head, "err", err)
		return item
	}
	change(&details)
	reshaped, err := domain.NewLadoVerifyItem(item.Kind, outcome, code, details)
	if err != nil {
		s.deps.Log.Warn("LADO could not apply the rule's operation to the commit message item", "session", in.exec.SessionID,
			"head", in.head, "err", err)
		return item
	}
	return reshaped
}

// ruleOutcomeSummary lists the commits and the PR title the validator did
// not find in order, one per line.
func ruleOutcomeSummary(item domain.LadoVerifyItem) string {
	var details domain.LadoCommitMessagesDetails
	if err := json.Unmarshal(item.Details, &details); err != nil {
		return ""
	}
	var lines []string
	for _, commit := range details.Commits {
		if commit.Result != MessageOK {
			lines = append(lines, shortCommit(commit.SHA)+" "+commit.Subject)
		}
	}
	if details.PRTitle.Result != MessageOK {
		lines = append(lines, "The pull request title: "+details.PRTitle.Text)
	}
	return headBytes(strings.Join(lines, "\n"), ruleOutcomeSummaryMax)
}

// ruleOutcomeScope is an execution's PR: a multi-repository execution
// verifies one head per PR.
type ruleOutcomeScope struct {
	session domain.SessionID
	prURL   string
}

// ruleOutcomeKey is a rule's item.
type ruleOutcomeKey struct {
	rule domain.LadoRuleID
	kind domain.LadoVerifyKind
}

// ruleOutcomeRow is what the loop knows of one row: none, or the verdict
// it wrote.
type ruleOutcomeRow struct {
	present bool
	outcome domain.LadoVerifyOutcome
	code    string
	summary string
}

// ruleOutcomeState is what the loop knows of the rows of the head of an
// execution's PR it verified last. A key it does not hold may have a row
// from before (after a restart, or a head it left and came back to).
type ruleOutcomeState struct {
	head string
	rows map[ruleOutcomeKey]ruleOutcomeRow
}

// recordRuleOutcome writes the validator's verdict on the head unless the
// loop wrote the same one already.
func (s *Service) recordRuleOutcome(ctx context.Context, in headInputs, rule validatorRule, item domain.LadoVerifyItem) {
	if !rule.recorded() {
		return
	}
	key := ruleOutcomeKey{rule: rule.id, kind: item.Kind}
	want := ruleOutcomeRow{present: true, outcome: item.Outcome, code: item.Code, summary: ruleOutcomeSummary(item)}
	state := s.ruleOutcomeState(in)
	if known, ok := state.rows[key]; ok && known == want {
		return
	}
	now := s.now()
	_, err := s.deps.Store.UpsertLadoRuleOutcome(ctx, domain.LadoRuleOutcome{
		RuleID:             rule.id,
		RuleVersionID:      rule.versionID,
		Operation:          rule.operation,
		TaskID:             in.exec.TaskID,
		ExecutionSessionID: string(in.exec.SessionID),
		PRURL:              in.exec.PR.URL,
		HeadSHA:            in.head,
		ItemKind:           item.Kind,
		Outcome:            item.Outcome,
		Code:               item.Code,
		Summary:            want.summary,
		CreatedAt:          now,
		UpdatedAt:          now,
	})
	if err != nil {
		s.deps.Log.Warn("LADO could not record a rule's verdict", "session", in.exec.SessionID, "head", in.head,
			"rule", rule.id, "item", item.Kind, "err", err)
		delete(state.rows, key)
	} else {
		state.rows[key] = want
	}
	s.setRuleOutcomeState(in, state)
}

// clearRuleOutcome removes the head's row of the rule's item unless the
// loop knows there is none.
func (s *Service) clearRuleOutcome(ctx context.Context, in headInputs, rule validatorRule, kind domain.LadoVerifyKind) {
	if !rule.recorded() {
		return
	}
	key := ruleOutcomeKey{rule: rule.id, kind: kind}
	state := s.ruleOutcomeState(in)
	if known, ok := state.rows[key]; ok && !known.present {
		return
	}
	if _, err := s.deps.Store.DeleteLadoRuleOutcome(ctx, rule.id, string(in.exec.SessionID), in.exec.PR.URL, in.head, kind); err != nil {
		s.deps.Log.Warn("LADO could not remove a rule's verdict that passes now", "session", in.exec.SessionID, "head", in.head,
			"rule", rule.id, "item", kind, "err", err)
		delete(state.rows, key)
	} else {
		state.rows[key] = ruleOutcomeRow{}
	}
	s.setRuleOutcomeState(in, state)
}

// ruleOutcomeState returns a copy of what the loop knows of the rows of the
// head of the execution's PR: nothing for a head it did not write last.
func (s *Service) ruleOutcomeState(in headInputs) ruleOutcomeState {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, ok := s.ruleOutcomes[ruleOutcomeScope{session: in.exec.SessionID, prURL: in.exec.PR.URL}]
	if !ok || state.head != in.head {
		return ruleOutcomeState{head: in.head, rows: map[ruleOutcomeKey]ruleOutcomeRow{}}
	}
	state.rows = maps.Clone(state.rows)
	return state
}

// setRuleOutcomeState keeps what the loop knows of the rows of the
// execution's PR: one head, the one it verified last.
func (s *Service) setRuleOutcomeState(in headInputs, state ruleOutcomeState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ruleOutcomes == nil {
		s.ruleOutcomes = map[ruleOutcomeScope]ruleOutcomeState{}
	}
	s.ruleOutcomes[ruleOutcomeScope{session: in.exec.SessionID, prURL: in.exec.PR.URL}] = state
}

// markRuleFixRequested marks the head's row of an enforce rule's item once
// LADO asked the worker to fix it: such heads count toward the block limit.
func (s *Service) markRuleFixRequested(ctx context.Context, in headInputs, item domain.LadoVerifyItem) {
	if item.Kind != domain.LadoVerifyCommitMessages || in.validators.commitLocale == nil {
		return
	}
	rule := in.validators.commitLocaleRule
	if !rule.recorded() || rule.operation != domain.LadoRuleEnforce {
		return
	}
	if err := s.deps.Store.MarkLadoRuleOutcomeFixRequested(ctx, rule.id, string(in.exec.SessionID), in.exec.PR.URL, in.head, item.Kind); err != nil {
		s.deps.Log.Warn("LADO could not record that it asked a worker to fix a rule's item", "session", in.exec.SessionID,
			"head", in.head, "rule", rule.id, "item", item.Kind, "err", err)
	}
}

// requestBlockLimit tells the live worker, once per head, that LADO handed
// an item an enforce rule kept blocking to the developer, so the worker
// stops fixing it.
func (s *Service) requestBlockLimit(ctx context.Context, in headInputs, ev evaluation, notified []string) []string {
	if s.deps.Sender == nil || !in.live || slices.Contains(notified, notifiedRuleBlockLimit) {
		return notified
	}
	i := slices.IndexFunc(ev.items, func(item domain.LadoVerifyItem) bool {
		return item.Outcome == domain.LadoVerifyConfirm && item.Code == domain.LadoCodeRuleBlockLimit
	})
	if i < 0 {
		return notified
	}
	item := ev.items[i]
	message := fmt.Sprintf("LADO checked head %s of your pull request. The %s item failed again after LADO asked you to fix it "+
		"on %d earlier heads, so LADO handed it to the developer, who decides it when approving the integration. "+
		"Do not change anything for this item any more; carry on with the rest of your task. "+
		"LADO still asks you to fix any other item that fails.", shortCommit(in.head), item.Kind, domain.LadoRuleBlockLimit)
	if err := s.deps.Sender.Send(ctx, in.owner, message); err != nil {
		s.deps.Log.Warn("LADO could not tell a worker it handed an item to the developer; it tries again", "session", in.owner,
			"head", in.head, "item", item.Kind, "err", err)
		return notified
	}
	return append(slices.Clone(notified), notifiedRuleBlockLimit)
}
