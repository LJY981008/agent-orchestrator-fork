package ladoproposal

import (
	"context"
	"errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopolicy"
)

func impactProjects(impact *domain.LadoRuleProposalImpact) []domain.ProjectID {
	if impact == nil {
		return nil
	}
	var out []domain.ProjectID
	for _, p := range impact.Projects {
		out = append(out, p.ID)
	}
	return out
}

func TestListAddProposalCarriesBothImpacts(t *testing.T) {
	f := newFixture(t)
	f.rules.projects = []domain.ProjectID{testProject, "proj-2"}
	p := addProposal(t, f, "impact")

	views, err := f.svc.List(context.Background(), domain.LadoRuleProposalFilter{State: domain.LadoRuleProposalPending})
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 || views[0].ID != p.ID {
		t.Fatalf("views = %+v", views)
	}
	v := views[0]
	if got := impactProjects(v.ImpactProject); len(got) != 1 || got[0] != testProject || len(v.ImpactProject.Tasks) != 1 {
		t.Fatalf("project impact = %+v, want the project only", v.ImpactProject)
	}
	if got := impactProjects(v.ImpactGlobal); len(got) != 2 || len(v.ImpactGlobal.Tasks) != 2 {
		t.Fatalf("global impact = %+v, want every project", v.ImpactGlobal)
	}
	if len(f.rules.creates) != 2 {
		t.Fatalf("creates = %d, want two dry runs", len(f.rules.creates))
	}
	for _, in := range f.rules.creates {
		if !in.DryRun || in.RuleID != "" {
			t.Fatalf("create input = %+v, want a dry run without the rule id", in)
		}
	}
	if rules, _ := f.rules.List(context.Background(), true); len(rules) != 0 {
		t.Fatal("a dry run made a rule")
	}
}

func TestListLeavesOutImpactTheRuleServiceRefuses(t *testing.T) {
	f := newFixture(t)
	addProposal(t, f, "refused")
	f.rules.createErr = func(in ladopolicy.CreateInput) error {
		if in.Scope == domain.LadoScopeProject {
			return errors.New("LADO_SCOPE_NOT_FOUND")
		}
		return nil
	}
	views, err := f.svc.List(context.Background(), domain.LadoRuleProposalFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if views[0].ImpactProject != nil || views[0].ImpactGlobal == nil {
		t.Fatalf("view = %+v, want only the global impact", views[0])
	}
}

func TestListDecidedAddProposalHasNoImpact(t *testing.T) {
	f := newFixture(t)
	p := addProposal(t, f, "decided")
	if _, err := f.svc.Reject(context.Background(), p.ID, ""); err != nil {
		t.Fatal(err)
	}
	views, err := f.svc.List(context.Background(), domain.LadoRuleProposalFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if views[0].ImpactProject != nil || views[0].ImpactGlobal != nil || len(f.rules.creates) != 0 {
		t.Fatalf("view = %+v, want no impact for a decided proposal", views[0])
	}
}

func TestListRetireProposalCarriesTarget(t *testing.T) {
	f := newFixture(t)
	f.rules.projects = []domain.ProjectID{testProject}
	rule := oldRule(f, "lado-rule-old", 200*day)
	f.rules.put(rule)
	hitAt := f.now.Add(-150 * day)
	f.store.hits[rule.ID] = domain.LadoRuleHit{RuleID: rule.ID, LastHitAt: hitAt, HitCount: 2}
	never := oldRule(f, "lado-rule-never", 200*day)
	f.rules.put(never)
	pHit := retireProposal(t, f, rule)
	pNever := retireProposal(t, f, never)

	views, err := f.svc.List(context.Background(), domain.LadoRuleProposalFilter{})
	if err != nil {
		t.Fatal(err)
	}
	byID := map[domain.LadoRuleProposalID]domain.LadoRuleProposalView{}
	for _, v := range views {
		byID[v.ID] = v
	}
	v := byID[pHit.ID]
	if v.TargetCurrentVersion != 1 || v.TargetName != rule.Version.Content.Name ||
		v.TargetInstruction != rule.Version.Content.Instruction || v.TargetLastHitAt == nil || !v.TargetLastHitAt.Equal(hitAt) {
		t.Fatalf("retire view = %+v", v)
	}
	if got := impactProjects(v.ImpactGlobal); len(got) != 1 || v.ImpactProject != nil {
		t.Fatalf("retire impact = %+v / %+v", v.ImpactGlobal, v.ImpactProject)
	}
	if byID[pNever.ID].TargetLastHitAt != nil {
		t.Fatal("a rule never hit has a last hit")
	}
	for _, in := range f.rules.updates {
		if !in.DryRun {
			t.Fatalf("listing changed a rule: %+v", in)
		}
	}

	// A target that changed has its new version and no impact.
	changed := rule
	changed.Version.Number = 3
	f.rules.put(changed)
	views, err = f.svc.List(context.Background(), domain.LadoRuleProposalFilter{State: domain.LadoRuleProposalPending})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range views {
		if v.ID == pHit.ID && (v.TargetCurrentVersion != 3 || v.ImpactGlobal != nil) {
			t.Fatalf("changed target view = %+v", v)
		}
	}
}

// Every dry run of one list shares one impact memo, so the rule service reads
// the projects and the tasks once per list; the next list takes a new one
// (issue #173).
func TestListSharesOneImpactMemo(t *testing.T) {
	f := newFixture(t)
	f.rules.projects = []domain.ProjectID{testProject}
	rule := oldRule(f, "lado-rule-old", 200*day)
	f.rules.put(rule)
	addProposal(t, f, "first")
	addProposal(t, f, "second")
	retireProposal(t, f, rule)

	memos := func(t *testing.T) []*ladopolicy.ImpactMemo {
		t.Helper()
		f.rules.mu.Lock()
		defer f.rules.mu.Unlock()
		var out []*ladopolicy.ImpactMemo
		for _, in := range f.rules.creates {
			out = append(out, in.ImpactMemo)
		}
		for _, in := range f.rules.updates {
			out = append(out, in.ImpactMemo)
		}
		f.rules.creates, f.rules.updates = nil, nil
		return out
	}
	list := func(t *testing.T) *ladopolicy.ImpactMemo {
		t.Helper()
		if _, err := f.svc.List(context.Background(), domain.LadoRuleProposalFilter{State: domain.LadoRuleProposalPending}); err != nil {
			t.Fatal(err)
		}
		got := memos(t)
		// Two dry runs for each add proposal and one for the retire one.
		if len(got) != 5 || got[0] == nil {
			t.Fatalf("dry runs carried memos %v, want five, the first not nil", got)
		}
		for _, m := range got {
			if m != got[0] {
				t.Fatalf("dry runs carried memos %v, want one for the whole list", got)
			}
		}
		return got[0]
	}

	first := list(t)
	if second := list(t); second == first {
		t.Fatal("the next list reused the memo of the one before")
	}
}
