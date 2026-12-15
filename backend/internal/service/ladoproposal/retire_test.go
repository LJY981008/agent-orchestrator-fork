package ladoproposal

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

const day = 24 * time.Hour

// oldRule is a user rule whose active version is age old.
func oldRule(f *fixture, id domain.LadoRuleID, age time.Duration) domain.LadoRule {
	rule := userRule(id, string(id))
	rule.Version.CreatedAt = f.now.Add(-age)
	rule.CreatedAt = rule.Version.CreatedAt
	return rule
}

// enabledSince turns the runs on, first at enabledAt.
func enabledSince(f *fixture, enabledAt time.Time) domain.LadoRuleProposalSettings {
	settings := domain.DefaultLadoRuleProposalSettings()
	settings.Enabled, settings.EnabledAt = true, &enabledAt
	f.store.settings = &settings
	return settings
}

func retireProposals(f *fixture) []domain.LadoRuleProposal {
	var out []domain.LadoRuleProposal
	for _, p := range f.store.stored() {
		if p.Kind == domain.LadoRuleProposalRetire {
			out = append(out, p)
		}
	}
	return out
}

func TestProposeRetiresOnlyLongUnneededUserRules(t *testing.T) {
	f := newFixture(t)
	builtin := oldRule(f, "lado-builtin", 400*day)
	builtin.Builtin = true
	protected := oldRule(f, "lado-protected", 400*day)
	protected.Builtin, protected.Protected = true, true
	planRole := oldRule(f, "lado-rule-plan-role", 400*day)
	planRole.Version.Content.Enforcement = []domain.LadoEnforcement{domain.LadoEnforcementPlanRole}
	archived := oldRule(f, "lado-rule-archived", 400*day)
	archived.ArchivedAt = f.now.Add(-200 * day)
	stale := oldRule(f, "lado-rule-stale", 200*day)
	recent := oldRule(f, "lado-rule-recent", 30*day)
	hit := oldRule(f, "lado-rule-hit", 200*day)
	for _, r := range []domain.LadoRule{builtin, protected, planRole, archived, stale, recent, hit} {
		f.rules.put(r)
	}
	f.store.hits[hit.ID] = domain.LadoRuleHit{RuleID: hit.ID, LastHitAt: f.now.Add(-10 * day), HitCount: 1}
	settings := enabledSince(f, f.now.Add(-300*day))

	made, err := f.svc.proposeRetires(context.Background(), settings)
	if err != nil {
		t.Fatal(err)
	}
	got := retireProposals(f)
	if made != 1 || len(got) != 1 {
		t.Fatalf("made %d, stored %+v, want one proposal for the stale rule", made, got)
	}
	p := got[0]
	if p.TargetRuleID != stale.ID || p.TargetVersion != 1 || p.Key != domain.LadoRuleRetireKey(stale.ID, 1) ||
		p.Scope != domain.LadoScopeGlobal || p.ScopeID != "" || p.ProjectID != "" ||
		p.State != domain.LadoRuleProposalPending || p.Instruction != stale.Version.Content.Instruction {
		t.Fatalf("retire proposal = %+v", p)
	}
	if f.runner.calls() != 0 {
		t.Fatal("a retire proposal called the agent")
	}
}

func TestProposeRetiresWaitsRetireAfterDaysFromEnabling(t *testing.T) {
	f := newFixture(t)
	f.rules.put(oldRule(f, "lado-rule-stale", 400*day))
	settings := enabledSince(f, f.now.Add(-10*day))
	if made, err := f.svc.proposeRetires(context.Background(), settings); err != nil || made != 0 {
		t.Fatalf("made %d, %v; want none within retireAfterDays of turning the runs on", made, err)
	}
	settings.EnabledAt = nil
	if made, err := f.svc.proposeRetires(context.Background(), settings); err != nil || made != 0 {
		t.Fatalf("made %d, %v; want none while never turned on", made, err)
	}
}

func TestProposeRetiresDoesNotRepeat(t *testing.T) {
	f := newFixture(t)
	stale := oldRule(f, "lado-rule-stale", 200*day)
	f.rules.put(stale)
	settings := enabledSince(f, f.now.Add(-300*day))
	ctx := context.Background()
	if _, err := f.svc.proposeRetires(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if made, err := f.svc.proposeRetires(ctx, settings); err != nil || made != 0 {
		t.Fatalf("made %d, %v while a proposal is pending", made, err)
	}
	if _, err := f.svc.Reject(ctx, retireProposals(f)[0].ID, "still needed"); err != nil {
		t.Fatal(err)
	}
	if made, err := f.svc.proposeRetires(ctx, settings); err != nil || made != 0 {
		t.Fatalf("made %d, %v after a rejection of the same version", made, err)
	}
	if got := retireProposals(f); len(got) != 1 {
		t.Fatalf("retire proposals = %d, want 1", len(got))
	}
}

func TestProposeRetiresSkipsKeyHeldPastTheList(t *testing.T) {
	f := newFixture(t)
	f.rules.put(oldRule(f, "lado-rule-stale", 200*day))
	settings := enabledSince(f, f.now.Add(-300*day))
	f.store.insertErr = func(domain.LadoRuleProposal) error { return domain.ErrLadoRuleProposalDuplicateKey }
	if made, err := f.svc.proposeRetires(context.Background(), settings); err != nil || made != 0 {
		t.Fatalf("made %d, %v; want a duplicate key skipped", made, err)
	}
}

func TestSettleRetiresClosesChangedTargets(t *testing.T) {
	f := newFixture(t)
	edited := oldRule(f, "lado-rule-edited", 200*day)
	gone := oldRule(f, "lado-rule-gone", 200*day)
	elsewhere := oldRule(f, "lado-rule-elsewhere", 200*day)
	unchanged := oldRule(f, "lado-rule-unchanged", 200*day)
	ours := oldRule(f, "lado-rule-ours", 200*day)
	for _, r := range []domain.LadoRule{edited, gone, elsewhere, unchanged, ours} {
		f.rules.put(r)
	}
	ctx := context.Background()
	pEdited := retireProposal(t, f, edited)
	pGone := retireProposal(t, f, gone)
	pElsewhere := retireProposal(t, f, elsewhere)
	pUnchanged := retireProposal(t, f, unchanged)
	pOurs := retireProposal(t, f, ours)
	other := addProposal(t, f, "an-add-proposal")

	edited.Version.Number = 2
	f.rules.put(edited)
	f.rules.mu.Lock()
	f.rules.rules = removeRule(f.rules.rules, gone.ID)
	f.rules.mu.Unlock()
	elsewhere.ArchivedAt = f.now
	f.rules.put(elsewhere)
	// The rule service archived ours for its proposal, and the approval was
	// not recorded.
	f.store.transitionErr = func(domain.LadoRuleProposalTransition) error { return errWriteFailed }
	if _, err := f.svc.Approve(ctx, pOurs.ID, domain.LadoRuleProposalApproval{}); !errors.Is(err, errWriteFailed) {
		t.Fatalf("Approve = %v", err)
	}
	f.store.transitionErr = nil
	if rule, _ := f.rules.get(ours.ID); rule.ArchivedAt.IsZero() {
		t.Fatal("ours is not archived")
	}

	closed, err := f.svc.settleRetires(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if closed != 4 {
		t.Fatalf("closed = %d, want 4", closed)
	}
	want := map[domain.LadoRuleProposalID]domain.LadoRuleProposalState{
		pEdited.ID:    domain.LadoRuleProposalStale,
		pGone.ID:      domain.LadoRuleProposalStale,
		pElsewhere.ID: domain.LadoRuleProposalStale,
		pUnchanged.ID: domain.LadoRuleProposalPending,
		pOurs.ID:      domain.LadoRuleProposalApproved,
		other.ID:      domain.LadoRuleProposalPending,
	}
	for id, state := range want {
		if got := proposalOf(t, f, id); got.State != state {
			t.Fatalf("proposal %s (%s) = %s, want %s", id, got.TargetRuleID, got.State, state)
		}
	}
	if got := proposalOf(t, f, pOurs.ID); got.RuleID != ours.ID {
		t.Fatalf("approved retire proposal rule = %q", got.RuleID)
	}
}

func removeRule(rules []domain.LadoRule, id domain.LadoRuleID) []domain.LadoRule {
	out := rules[:0]
	for _, r := range rules {
		if r.ID != id {
			out = append(out, r)
		}
	}
	return out
}
