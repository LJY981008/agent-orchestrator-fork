package ladoproposal

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopolicy"
)

var errWriteFailed = errors.New("disk I/O error")

// addProposal stores a pending add proposal of the test project.
func addProposal(t *testing.T, f *fixture, key string) domain.LadoRuleProposal {
	t.Helper()
	p, err := f.store.InsertLadoRuleProposal(context.Background(), domain.LadoRuleProposal{
		ProjectID: testProject, Kind: domain.LadoRuleProposalAdd, State: domain.LadoRuleProposalPending,
		Key: key, Scope: domain.LadoScopeProject, ScopeID: string(testProject),
		Name: "Proposed " + key, Category: "code", Instruction: "Do " + key + ".",
		Enforcement: domain.LadoEnforcementPrompt, CreatedAt: f.now,
		Role: domain.LadoRuleRoleWorker, Means: domain.LadoRuleMeansInstruction,
		Case: domain.LadoRuleFailureCase{Asked: "do " + key, Did: "did not", Right: "do " + key},
	}, domain.LadoAuditEvent{At: f.now, Actor: actorLADO})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// retireProposal stores a pending retire proposal of the rule at its version.
func retireProposal(t *testing.T, f *fixture, rule domain.LadoRule) domain.LadoRuleProposal {
	t.Helper()
	p, err := f.store.InsertLadoRuleProposal(context.Background(), domain.LadoRuleProposal{
		Kind: domain.LadoRuleProposalRetire, State: domain.LadoRuleProposalPending,
		Key: domain.LadoRuleRetireKey(rule.ID, rule.Version.Number), Scope: domain.LadoScopeGlobal,
		Name: rule.Version.Content.Name, Instruction: rule.Version.Content.Instruction,
		Enforcement: domain.LadoEnforcementPrompt, TargetRuleID: rule.ID, TargetVersion: rule.Version.Number,
		CreatedAt: f.now,
	}, domain.LadoAuditEvent{At: f.now, Actor: actorLADO})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func proposalOf(t *testing.T, f *fixture, id domain.LadoRuleProposalID) domain.LadoRuleProposal {
	t.Helper()
	p, err := f.store.LadoRuleProposal(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func lastAudit(f *fixture) domain.LadoAuditEvent {
	f.store.mu.Lock()
	defer f.store.mu.Unlock()
	return f.store.audits[len(f.store.audits)-1]
}

func ptr(s string) *string { return &s }

func TestApproveAddCreatesProjectRuleWithEdits(t *testing.T) {
	f := newFixture(t)
	p := addProposal(t, f, "use-internal-errors")

	got, err := f.svc.Approve(context.Background(), p.ID, domain.LadoRuleProposalApproval{
		Name: ptr("  고친 이름 "), Instruction: ptr("고친 본문."),
	})
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	wantRule := domain.LadoRuleProposalRuleID(p.ID)
	if got.State != domain.LadoRuleProposalApproved || got.RuleID != wantRule || got.DecidedActor != actorDeveloper {
		t.Fatalf("proposal = %+v, want approved with rule %s", got, wantRule)
	}
	if len(f.rules.creates) != 1 {
		t.Fatalf("creates = %d, want 1", len(f.rules.creates))
	}
	in := f.rules.creates[0]
	if in.RuleID != wantRule || in.ProposalID != string(p.ID) || in.DryRun {
		t.Fatalf("create input = %+v, want the proposal's rule id and proposal", in)
	}
	rule, ok := f.rules.get(wantRule)
	if !ok {
		t.Fatal("no rule was created")
	}
	content := rule.Version.Content
	if content.Name != "고친 이름" || content.Instruction != "고친 본문." || content.Category != "code" ||
		!slices.Equal(content.Enforcement, []domain.LadoEnforcement{domain.LadoEnforcementPrompt}) {
		t.Fatalf("rule content = %+v, want the edited texts as a prompt rule", content)
	}
	if rule.Global != domain.LadoBindingOff || len(rule.Overrides) != 1 ||
		rule.Overrides[0].Scope != domain.LadoScopeProject || rule.Overrides[0].ScopeID != string(testProject) ||
		rule.Overrides[0].State != domain.LadoBindingForceOn {
		t.Fatalf("rule bindings = %v / %+v, want Global off and the project forced on", rule.Global, rule.Overrides)
	}
	audit := lastAudit(f)
	var payload struct {
		Scope  domain.LadoRuleScope `json:"scope"`
		RuleID domain.LadoRuleID    `json:"ruleId"`
		Edited []string             `json:"edited"`
	}
	if err := json.Unmarshal(audit.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if audit.Action != domain.LadoAuditRuleProposalApproved || payload.RuleID != wantRule ||
		payload.Scope != domain.LadoScopeProject || !slices.Equal(payload.Edited, []string{"name", "instruction"}) {
		t.Fatalf("audit = %s %s", audit.Action, audit.Payload)
	}
}

func TestApproveAddInGlobalScope(t *testing.T) {
	f := newFixture(t)
	p := addProposal(t, f, "global-rule")
	if _, err := f.svc.Approve(context.Background(), p.ID, domain.LadoRuleProposalApproval{Scope: domain.LadoScopeGlobal}); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	rule, _ := f.rules.get(domain.LadoRuleProposalRuleID(p.ID))
	if rule.Global != domain.LadoBindingOn || len(rule.Overrides) != 0 {
		t.Fatalf("rule = %v / %+v, want on at Global", rule.Global, rule.Overrides)
	}
	if in := f.rules.creates[0]; in.Scope != domain.LadoScopeGlobal || in.ScopeID != "" || !in.On {
		t.Fatalf("create input = %+v", in)
	}
}

func TestApproveAddRetryAfterFailedTransitionKeepsOneRule(t *testing.T) {
	f := newFixture(t)
	p := addProposal(t, f, "retry-me")
	f.store.transitionErr = func(domain.LadoRuleProposalTransition) error { return errWriteFailed }
	if _, err := f.svc.Approve(context.Background(), p.ID, domain.LadoRuleProposalApproval{}); !errors.Is(err, errWriteFailed) {
		t.Fatalf("Approve = %v, want the failed write", err)
	}
	if proposalOf(t, f, p.ID).State != domain.LadoRuleProposalPending {
		t.Fatal("the proposal left pending although its approval was not recorded")
	}

	// Meanwhile the project's scope stopped passing the rule service's checks.
	f.store.transitionErr = nil
	f.rules.createErr = func(ladopolicy.CreateInput) error { return errors.New("LADO_SCOPE_NOT_FOUND") }
	got, err := f.svc.Approve(context.Background(), p.ID, domain.LadoRuleProposalApproval{})
	if err != nil {
		t.Fatalf("retried Approve: %v", err)
	}
	if got.State != domain.LadoRuleProposalApproved || got.RuleID != domain.LadoRuleProposalRuleID(p.ID) {
		t.Fatalf("proposal = %+v", got)
	}
	views, _ := f.rules.List(context.Background(), true)
	if len(views) != 1 {
		t.Fatalf("rules = %d, want the one the first try made", len(views))
	}
}

func TestApproveAddRefusesEmptyEdits(t *testing.T) {
	f := newFixture(t)
	p := addProposal(t, f, "empty-edit")
	_, err := f.svc.Approve(context.Background(), p.ID, domain.LadoRuleProposalApproval{Instruction: ptr("  ")})
	if !errors.Is(err, domain.ErrLadoRuleProposalInvalid) {
		t.Fatalf("Approve = %v, want invalid", err)
	}
	_, err = f.svc.Approve(context.Background(), p.ID, domain.LadoRuleProposalApproval{Name: ptr(strings.Repeat("이", domain.LadoRuleProposalNameMax+1))})
	if !errors.Is(err, domain.ErrLadoRuleProposalInvalid) {
		t.Fatalf("Approve = %v, want invalid for a long name", err)
	}
	if len(f.rules.creates) != 0 || proposalOf(t, f, p.ID).State != domain.LadoRuleProposalPending {
		t.Fatal("an invalid approval changed something")
	}
}

func TestApproveReturnsRuleServiceErrors(t *testing.T) {
	f := newFixture(t)
	p := addProposal(t, f, "name-taken")
	refusal := errors.New("LADO_RULE_NAME_TAKEN")
	f.rules.createErr = func(ladopolicy.CreateInput) error { return refusal }
	if _, err := f.svc.Approve(context.Background(), p.ID, domain.LadoRuleProposalApproval{}); !errors.Is(err, refusal) {
		t.Fatalf("Approve = %v, want the rule service's error", err)
	}
	if proposalOf(t, f, p.ID).State != domain.LadoRuleProposalPending {
		t.Fatal("a refused approval left pending")
	}
}

func TestApproveRetireArchivesRule(t *testing.T) {
	rule := userRule("lado-rule-old", "Old")
	f := newFixture(t, rule)
	p := retireProposal(t, f, rule)

	got, err := f.svc.Approve(context.Background(), p.ID, domain.LadoRuleProposalApproval{})
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if got.State != domain.LadoRuleProposalApproved || got.RuleID != rule.ID {
		t.Fatalf("proposal = %+v", got)
	}
	if archived, _ := f.rules.get(rule.ID); archived.ArchivedAt.IsZero() {
		t.Fatal("the rule is not archived")
	}
	if len(f.rules.updates) != 1 {
		t.Fatalf("updates = %d, want 1", len(f.rules.updates))
	}
	in := f.rules.updates[0]
	if in.BaseVersion != 1 || in.Archived == nil || !*in.Archived || in.ProposalID != string(p.ID) || in.DryRun {
		t.Fatalf("update input = %+v", in)
	}
}

func TestApproveRetireRetryAfterArchiveApproves(t *testing.T) {
	rule := userRule("lado-rule-old", "Old")
	f := newFixture(t, rule)
	p := retireProposal(t, f, rule)
	f.store.transitionErr = func(domain.LadoRuleProposalTransition) error { return errWriteFailed }
	if _, err := f.svc.Approve(context.Background(), p.ID, domain.LadoRuleProposalApproval{}); !errors.Is(err, errWriteFailed) {
		t.Fatalf("Approve = %v, want the failed write", err)
	}
	f.store.transitionErr = nil

	got, err := f.svc.Approve(context.Background(), p.ID, domain.LadoRuleProposalApproval{})
	if err != nil {
		t.Fatalf("retried Approve: %v", err)
	}
	if got.State != domain.LadoRuleProposalApproved || len(f.rules.updates) != 1 {
		t.Fatalf("proposal = %+v after %d updates, want approved without archiving again", got, len(f.rules.updates))
	}
}

func TestApproveRetireOfChangedRuleIsStale(t *testing.T) {
	rule := userRule("lado-rule-old", "Old")
	f := newFixture(t, rule)
	p := retireProposal(t, f, rule)
	changed := rule
	changed.Version.Number = 2
	f.rules.put(changed)

	_, err := f.svc.Approve(context.Background(), p.ID, domain.LadoRuleProposalApproval{})
	if !errors.Is(err, domain.ErrLadoRuleProposalStale) {
		t.Fatalf("Approve = %v, want stale", err)
	}
	if got := proposalOf(t, f, p.ID); got.State != domain.LadoRuleProposalStale || got.DecisionReason == "" {
		t.Fatalf("proposal = %+v, want closed as stale", got)
	}
	if len(f.rules.updates) != 0 {
		t.Fatal("a stale proposal archived its target")
	}
}

func TestApproveRetireOfRuleArchivedElsewhereIsStale(t *testing.T) {
	rule := userRule("lado-rule-old", "Old")
	f := newFixture(t, rule)
	p := retireProposal(t, f, rule)
	archived := rule
	archived.ArchivedAt = f.now
	f.rules.put(archived)

	if _, err := f.svc.Approve(context.Background(), p.ID, domain.LadoRuleProposalApproval{}); !errors.Is(err, domain.ErrLadoRuleProposalStale) {
		t.Fatalf("Approve = %v, want stale", err)
	}
}

func TestDecidedProposalRefusesAnotherDecision(t *testing.T) {
	f := newFixture(t)
	approved := addProposal(t, f, "approved")
	rejected := addProposal(t, f, "rejected")
	if _, err := f.svc.Approve(context.Background(), approved.ID, domain.LadoRuleProposalApproval{}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Reject(context.Background(), rejected.ID, "not needed"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []domain.LadoRuleProposalID{approved.ID, rejected.ID} {
		if _, err := f.svc.Approve(context.Background(), id, domain.LadoRuleProposalApproval{}); !errors.Is(err, domain.ErrLadoRuleProposalDecided) {
			t.Fatalf("Approve(%s) = %v, want decided", id, err)
		}
		if _, err := f.svc.Reject(context.Background(), id, ""); !errors.Is(err, domain.ErrLadoRuleProposalDecided) {
			t.Fatalf("Reject(%s) = %v, want decided", id, err)
		}
	}
	if len(f.rules.creates) != 1 {
		t.Fatalf("creates = %d, want only the first approval's", len(f.rules.creates))
	}
}

func TestRejectKeepsReason(t *testing.T) {
	f := newFixture(t)
	p := addProposal(t, f, "reject-me")
	if _, err := f.svc.Reject(context.Background(), p.ID, strings.Repeat("이", domain.LadoRuleDecisionReasonMax+1)); !errors.Is(err, domain.ErrLadoRuleProposalInvalid) {
		t.Fatalf("Reject = %v, want invalid for a long reason", err)
	}
	got, err := f.svc.Reject(context.Background(), p.ID, "  오탐이 많다 ")
	if err != nil {
		t.Fatal(err)
	}
	if got.State != domain.LadoRuleProposalRejected || got.DecisionReason != "오탐이 많다" || got.DecidedActor != actorDeveloper {
		t.Fatalf("proposal = %+v", got)
	}
	if audit := lastAudit(f); audit.Action != domain.LadoAuditRuleProposalRejected {
		t.Fatalf("audit = %s", audit.Action)
	}
}

func TestDecideUnknownProposal(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.Approve(context.Background(), "nope", domain.LadoRuleProposalApproval{}); !errors.Is(err, domain.ErrLadoRuleProposalNotFound) {
		t.Fatalf("Approve = %v, want not found", err)
	}
	if _, err := f.svc.Reject(context.Background(), "nope", ""); !errors.Is(err, domain.ErrLadoRuleProposalNotFound) {
		t.Fatalf("Reject = %v, want not found", err)
	}
}

func TestApproveAndRejectDoNotOverlap(t *testing.T) {
	f := newFixture(t)
	p := addProposal(t, f, "race")
	errs := make(chan error, 2)
	go func() {
		_, err := f.svc.Approve(context.Background(), p.ID, domain.LadoRuleProposalApproval{})
		errs <- err
	}()
	go func() {
		_, err := f.svc.Reject(context.Background(), p.ID, "")
		errs <- err
	}()
	var decided int
	for range 2 {
		if err := <-errs; errors.Is(err, domain.ErrLadoRuleProposalDecided) {
			decided++
		} else if err != nil {
			t.Fatal(err)
		}
	}
	if decided != 1 {
		t.Fatalf("decided refusals = %d, want exactly one decision to win", decided)
	}
	got := proposalOf(t, f, p.ID)
	if (got.State == domain.LadoRuleProposalApproved) != (len(f.rules.creates) == 1) {
		t.Fatalf("proposal %s with %d creates", got.State, len(f.rules.creates))
	}
}

// issueProposal stores a pending issue proposal of the test project.
func issueProposal(t *testing.T, f *fixture, key string) domain.LadoRuleProposal {
	t.Helper()
	p, err := f.store.InsertLadoRuleProposal(context.Background(), domain.LadoRuleProposal{
		ProjectID: testProject, Kind: domain.LadoRuleProposalIssue, State: domain.LadoRuleProposalPending,
		Key: key, Scope: domain.LadoScopeProject, ScopeID: string(testProject), Name: "Gate " + key,
		Role: domain.LadoRuleRoleWorker, Means: domain.LadoRuleMeansToolGate, Change: "block " + key,
		Case:      domain.LadoRuleFailureCase{Asked: "keep " + key, Did: "broke " + key, Right: "keep " + key},
		Evidence:  []domain.LadoRuleEvidence{{Kind: domain.LadoRuleEvidenceReviewComment, SignalKey: "review:" + key, PRURL: prURL(1)}},
		CreatedAt: f.now,
	}, domain.LadoAuditEvent{At: f.now, Actor: actorLADO})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestApproveIssueFilesOnceAndRequestsThePlan(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	p := issueProposal(t, f, "push-guard")

	got, err := f.svc.Approve(ctx, p.ID, domain.LadoRuleProposalApproval{
		Issue: &domain.LadoRuleIssueApproval{Title: "고친 제목", Body: "고친 본문", Repository: "github:acme/app"},
	})
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if got.State != domain.LadoRuleProposalApproved || got.FilingState != domain.LadoRuleFilingFiled ||
		got.TaskID != "task-1" || got.IssueRef != "github:acme/app#1" || got.PlanRequestedAt == nil || got.PlanAttempts != 1 {
		t.Fatalf("approved = %+v", got)
	}
	in := f.tasks.creates[0]
	if in.ProjectID != testProject || in.Title != "고친 제목" || in.Body != "고친 본문" || in.Repository != "github:acme/app" || in.Proposal.ID != p.ID {
		t.Fatalf("create input = %+v", in)
	}
	if _, err := f.svc.Approve(ctx, p.ID, domain.LadoRuleProposalApproval{}); !errors.Is(err, domain.ErrLadoRuleProposalDecided) {
		t.Fatalf("second Approve = %v, want decided", err)
	}
	f.svc.follow(ctx)
	if len(f.tasks.creates) != 1 || len(f.tasks.plans) != 1 {
		t.Fatalf("creates = %d, plans = %d, want one each", len(f.tasks.creates), len(f.tasks.plans))
	}
	if _, err := f.store.InsertLadoRuleProposal(ctx, domain.LadoRuleProposal{
		ProjectID: testProject, Kind: domain.LadoRuleProposalIssue, Key: "push-guard", Scope: domain.LadoScopeGlobal,
		Name: "again", Means: domain.LadoRuleMeansToolGate,
	}, domain.LadoAuditEvent{At: f.now, Actor: actorLADO}); !errors.Is(err, domain.ErrLadoRuleProposalDuplicateKey) {
		t.Fatalf("same key while the approved issue's task is open = %v, want duplicate key", err)
	}
}

func TestApproveIssueAfterAStoppedDaemon(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	p := issueProposal(t, f, "push-guard")
	refuse := errors.New("tracker refused")
	f.tasks.createErr = func(domain.LadoRuleIssueInput) error { return refuse }
	if _, err := f.svc.Approve(ctx, p.ID, domain.LadoRuleProposalApproval{}); !errors.Is(err, refuse) {
		t.Fatalf("Approve = %v, want the tracker's refusal", err)
	}
	if got := proposalOf(t, f, p.ID); got.State != domain.LadoRuleProposalPending || got.FilingState != domain.LadoRuleFilingNone {
		t.Fatalf("after a refusal = %s/%s, want pending again", got.State, got.FilingState)
	}

	if ok, err := f.store.DecideLadoRuleProposalFiling(ctx, domain.LadoRuleProposalFilingDecision{
		ID: p.ID, From: domain.LadoRuleProposalPending, To: domain.LadoRuleProposalApproved,
		Filing: domain.LadoRuleFilingFiling, Actor: actorDeveloper, At: f.now,
	}); err != nil || !ok {
		t.Fatalf("leave it filing: %v %v", ok, err)
	}
	runCtx, cancel := context.WithCancel(ctx)
	f.svc.Start(runCtx)
	cancel()
	f.svc.Wait()
	if got := proposalOf(t, f, p.ID); got.FilingState != domain.LadoRuleFilingInterrupted {
		t.Fatalf("after Start = %s, want interrupted", got.FilingState)
	}
	f.svc.follow(ctx)
	if _, err := f.svc.Approve(ctx, p.ID, domain.LadoRuleProposalApproval{}); !errors.Is(err, domain.ErrLadoRuleProposalDecided) {
		t.Fatalf("Approve without retry = %v, want decided", err)
	}
	if _, err := f.svc.Approve(ctx, p.ID, domain.LadoRuleProposalApproval{Retry: true}); !errors.Is(err, refuse) {
		t.Fatalf("retry = %v, want the refusal", err)
	}
	if got := proposalOf(t, f, p.ID); got.FilingState != domain.LadoRuleFilingInterrupted {
		t.Fatalf("after a failed retry = %s, want interrupted", got.FilingState)
	}
	f.tasks.createErr = nil
	got, err := f.svc.Approve(ctx, p.ID, domain.LadoRuleProposalApproval{Retry: true})
	if err != nil || got.FilingState != domain.LadoRuleFilingFiled || len(f.tasks.plans) != 1 {
		t.Fatalf("retry = %+v, %v, plans %d", got, err, len(f.tasks.plans))
	}
	if len(f.tasks.creates) != 3 {
		t.Fatalf("creates = %d, want one per approval the developer sent", len(f.tasks.creates))
	}

	q := issueProposal(t, f, "other-guard")
	f.store.mu.Lock()
	f.store.proposals[f.store.index(q.ID)].State = domain.LadoRuleProposalApproved
	f.store.proposals[f.store.index(q.ID)].FilingState = domain.LadoRuleFilingInterrupted
	f.store.mu.Unlock()
	rejected, err := f.svc.Reject(ctx, q.ID, "아니다")
	if err != nil || rejected.State != domain.LadoRuleProposalRejected || rejected.FilingState != domain.LadoRuleFilingNone || rejected.DecisionReason != "아니다" {
		t.Fatalf("Reject interrupted = %+v, %v", rejected, err)
	}
}

func TestApproveRefusesAProposalWithoutACase(t *testing.T) {
	f := newFixture(t)
	p, err := f.store.InsertLadoRuleProposal(context.Background(), domain.LadoRuleProposal{
		ProjectID: testProject, Kind: domain.LadoRuleProposalAdd, Key: "old", Scope: domain.LadoScopeGlobal,
		Name: "Old", Instruction: "Do old.", CreatedAt: f.now,
	}, domain.LadoAuditEvent{At: f.now, Actor: actorLADO})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.Approve(context.Background(), p.ID, domain.LadoRuleProposalApproval{})
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || apiErr.Kind != apierr.KindConflict || apiErr.Code != needsRejudgeCode {
		t.Fatalf("Approve = %v, want the 409 %s", err, needsRejudgeCode)
	}
	if len(f.rules.creates) != 0 {
		t.Fatal("a rule was made for a proposal without a case")
	}
	if got, err := f.svc.Reject(context.Background(), p.ID, ""); err != nil || got.State != domain.LadoRuleProposalRejected {
		t.Fatalf("Reject = %+v, %v", got, err)
	}
}
