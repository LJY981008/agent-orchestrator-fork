package ladoproposal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// repeatedComments gives the project two PRs of two different tasks with the
// same inline review remark.
func repeatedComments(f *fixture) {
	f.store.materials[testProject] = domain.LadoRuleMaterials{
		PRs: []domain.LadoRuleMaterialPR{materialPR(1, "task-a"), materialPR(2, "task-b")},
		Comments: []domain.LadoRuleMaterialComment{
			inlineComment(1, "task-a", "c1", "backend/x.go", "Use internal/errors, not fmt.Errorf."),
			inlineComment(2, "task-b", "c2", "backend/y.go", "Again: errors must come from internal/errors."),
		},
	}
}

var errorsRule = workerCase(domain.LadoRuleCandidate{
	Key:          "Use Internal Errors",
	Name:         "internal/errors 를 쓴다",
	Category:     "code",
	Instruction:  "새 Go 코드의 오류는 internal/errors 로 만든다.",
	Rationale:    "두 작업에서 같은 지적",
	Signals:      []string{reviewKey(1, "c1"), reviewKey(2, "c2")},
	RelatedRules: []domain.LadoRuleID{"lado-rule-known", "lado-rule-missing"},
})

// workerCase makes c an instruction for workers, with its case and a reason
// for every stronger means.
func workerCase(c domain.LadoRuleCandidate) domain.LadoRuleCandidate {
	c.Role = domain.LadoRuleRoleWorker
	c.Means = domain.LadoRuleMeansInstruction
	c.Case = domain.LadoRuleFailureCase{Asked: "기능 하나를 고친다", Did: "다른 방식으로 고쳤다", Right: "정한 방식으로 고친다"}
	c.RuledOut = nil
	for _, m := range domain.LadoRuleMeansInstruction.Stronger() {
		c.RuledOut = append(c.RuledOut, domain.LadoRuleRuledOut{Means: m, Why: "이 사례는 " + string(m) + " 로 가릴 수 없다"})
	}
	return c
}

func userRule(id domain.LadoRuleID, name string) domain.LadoRule {
	return domain.LadoRule{ID: id, Global: domain.LadoBindingOn, Version: domain.LadoRuleVersion{Number: 1,
		Content: domain.LadoRuleContent{Name: name, Instruction: name + " instruction",
			Enforcement: []domain.LadoEnforcement{domain.LadoEnforcementPrompt}}}}
}

func runOnce(t *testing.T, f *fixture, trigger domain.LadoRuleProposalRunTrigger) domain.LadoRuleProposalRun {
	t.Helper()
	run, err := f.svc.RunOnce(context.Background(), testProject, trigger)
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	return run
}

func TestRunProposesRepeatedReviewComment(t *testing.T) {
	f := newFixture(t, userRule("lado-rule-known", "Known"))
	repeatedComments(f)
	f.runner.reply = script(draftReply(t, errorsRule), holdAll(t, "use-internal-errors"))

	run := runOnce(t, f, domain.LadoRuleRunManual)

	if run.State != domain.LadoRuleRunDone || run.Proposed != 1 || run.Candidates != 1 || run.Calls != 5 {
		t.Fatalf("run = %+v, want done with 1 proposal of 1 candidate in 5 calls", run)
	}
	if got := f.runner.calls(); got != 5 {
		t.Fatalf("runner calls = %d, want 5 (1 draft + 4 critiques)", got)
	}
	if run.PRs != 2 || run.Signals != 2 || run.SignalsSHA256 == "" || run.FinishedAt == nil {
		t.Fatalf("run counts = %+v", run)
	}
	proposals := f.store.stored()
	if len(proposals) != 1 {
		t.Fatalf("proposals = %d, want 1", len(proposals))
	}
	p := proposals[0]
	if p.State != domain.LadoRuleProposalPending || p.Kind != domain.LadoRuleProposalAdd || p.Key != "use-internal-errors" ||
		p.Scope != domain.LadoScopeProject || p.ScopeID != string(testProject) || p.RunID != run.ID ||
		p.Enforcement != domain.LadoEnforcementPrompt {
		t.Fatalf("proposal = %+v", p)
	}
	var urls []string
	for _, e := range p.Evidence {
		urls = append(urls, e.PRURL)
	}
	if !slices.Contains(urls, prURL(1)) || !slices.Contains(urls, prURL(2)) {
		t.Fatalf("evidence PRs = %v, want both PRs", urls)
	}
	if len(p.Critiques) != 4 {
		t.Fatalf("critiques = %+v, want one per lens", p.Critiques)
	}
	for i, lens := range domain.LadoRuleCritiqueLenses() {
		if p.Critiques[i].Lens != lens || p.Critiques[i].Verdict != domain.LadoRuleVerdictHold {
			t.Fatalf("critique %d = %+v", i, p.Critiques[i])
		}
	}
	if !slices.Equal(p.RelatedRules, []domain.LadoRuleID{"lado-rule-known"}) {
		t.Fatalf("related rules = %v, want only the active one", p.RelatedRules)
	}
	for i := 1; i <= 5; i++ {
		if f.runner.systems[i-1] != systemPrompt || f.runner.models[i-1] != "plan-model" {
			t.Fatalf("call %d: system or model not the plan stage's", i)
		}
	}
	if draft := f.runner.prompt(1); !strings.Contains(draft, reviewKey(1, "c1")) || !strings.Contains(draft, "Korean") {
		t.Fatalf("draft prompt lacks the signals or the language:\n%s", draft)
	}
	if lensOf(f.runner.prompt(2)) != domain.LadoRuleLensStrongest || lensOf(f.runner.prompt(5)) != domain.LadoRuleLensCheckable {
		t.Fatal("critiques did not run in lens order")
	}
}

func TestRunSkipsSingleOccurrence(t *testing.T) {
	cases := map[string]func(t *testing.T, f *fixture){
		"one PR only": func(_ *testing.T, f *fixture) {
			f.store.materials[testProject] = domain.LadoRuleMaterials{
				PRs:      []domain.LadoRuleMaterialPR{materialPR(1, "task-a")},
				Comments: []domain.LadoRuleMaterialComment{inlineComment(1, "task-a", "c1", "x.go", "Use internal/errors.")},
			}
		},
		"unrelated failure in another PR": func(t *testing.T, f *fixture) {
			f.store.materials[testProject] = domain.LadoRuleMaterials{
				PRs:      []domain.LadoRuleMaterialPR{materialPR(1, "task-a"), materialPR(2, "task-b")},
				Comments: []domain.LadoRuleMaterialComment{inlineComment(1, "task-a", "c1", "x.go", "Use internal/errors.")},
				Failures: []domain.LadoRuleMaterialFailure{commandFailure(t, 2, "task-b", "lint")},
			}
		},
		"failures of different commands": func(t *testing.T, f *fixture) {
			f.store.materials[testProject] = domain.LadoRuleMaterials{
				PRs: []domain.LadoRuleMaterialPR{materialPR(1, "task-a"), materialPR(2, "task-b")},
				Failures: []domain.LadoRuleMaterialFailure{
					commandFailure(t, 1, "task-a", "lint"), commandFailure(t, 2, "task-b", "test"),
				},
			}
		},
		"a comment without a file in the other task": func(_ *testing.T, f *fixture) {
			general := inlineComment(2, "task-b", "c2", "", "Use internal/errors.")
			f.store.materials[testProject] = domain.LadoRuleMaterials{
				PRs: []domain.LadoRuleMaterialPR{materialPR(1, "task-a"), materialPR(2, "task-b")},
				Comments: []domain.LadoRuleMaterialComment{
					inlineComment(1, "task-a", "c1", "x.go", "Use internal/errors."), general,
				},
			}
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			setup(t, f)
			f.runner.reply = script(draftReply(t, errorsRule), holdAll(t, "use-internal-errors"))
			run := runOnce(t, f, domain.LadoRuleRunManual)
			assertTooFewPRs(t, f, run)
		})
	}
}

func TestRunSkipsSameTaskPRs(t *testing.T) {
	f := newFixture(t)
	// One task, two PRs: a multi-repo task's front and back, or a part PR and
	// the integration PR.
	f.store.materials[testProject] = domain.LadoRuleMaterials{
		PRs: []domain.LadoRuleMaterialPR{materialPR(1, "task-a"), materialPR(2, "task-a")},
		Comments: []domain.LadoRuleMaterialComment{
			inlineComment(1, "task-a", "c1", "back/x.go", "Use internal/errors."),
			inlineComment(2, "task-a", "c2", "front/y.ts", "Use internal/errors."),
		},
		Failures: []domain.LadoRuleMaterialFailure{
			commandFailure(t, 1, "task-a", "lint"), commandFailure(t, 2, "task-a", "lint"),
		},
	}
	f.runner.reply = script(draftReply(t, errorsRule), holdAll(t, "use-internal-errors"))
	run := runOnce(t, f, domain.LadoRuleRunManual)
	assertTooFewPRs(t, f, run)
}

func assertTooFewPRs(t *testing.T, f *fixture, run domain.LadoRuleProposalRun) {
	t.Helper()
	if run.State != domain.LadoRuleRunNothingToDo || run.Reason != domain.LadoRuleRunReasonTooFewPRs || run.Calls != 0 {
		t.Fatalf("run = %+v, want nothing_to_do too_few_prs without calls", run)
	}
	if got := f.runner.calls(); got != 0 {
		t.Fatalf("runner calls = %d, want 0", got)
	}
	if got := len(f.store.stored()); got != 0 {
		t.Fatalf("proposals = %d, want 0", got)
	}
}

// assertRefused checks a run that drafted but proposed nothing, refusing key
// for reason.
func assertRefused(t *testing.T, f *fixture, run domain.LadoRuleProposalRun, key, reason string, calls int) {
	t.Helper()
	if run.State != domain.LadoRuleRunDone || run.Proposed != 0 || run.Calls != calls {
		t.Fatalf("run = %+v, want done with no proposal in %d calls", run, calls)
	}
	for _, p := range f.store.stored() {
		if p.State == domain.LadoRuleProposalPending {
			t.Fatalf("pending proposal %+v, want none", p)
		}
	}
	for _, r := range run.Refuted {
		if r.Key == key && r.Reason == reason {
			return
		}
	}
	t.Fatalf("refuted = %+v, want %s for %s", run.Refuted, key, reason)
}

func TestRunRefusesSinglePRCandidate(t *testing.T) {
	cases := map[string]domain.LadoRuleCandidate{
		"two comments of one PR": withSignals(errorsRule, reviewKey(1, "c1"), reviewKey(1, "c3")),
		"two PRs of one task":    withSignals(errorsRule, reviewKey(1, "c1"), reviewKey(3, "c4")),
	}
	for name, candidate := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			repeatedComments(f)
			m := f.store.materials[testProject]
			m.PRs = append(m.PRs, materialPR(3, "task-a"))
			m.Comments = append(m.Comments,
				inlineComment(1, "task-a", "c3", "backend/z.go", "Same file, same remark."),
				inlineComment(3, "task-a", "c4", "front/z.ts", "Same task, other repository."))
			f.store.materials[testProject] = m
			f.runner.reply = script(draftReply(t, candidate), holdAll(t, "use-internal-errors"))

			run := runOnce(t, f, domain.LadoRuleRunManual)
			assertRefused(t, f, run, "use-internal-errors", domain.LadoRuleRefusedTooFewTasks, 1)
		})
	}
}

func TestRunRefusesMixedCitation(t *testing.T) {
	f := newFixture(t)
	f.store.materials[testProject] = domain.LadoRuleMaterials{
		PRs: []domain.LadoRuleMaterialPR{materialPR(1, "task-a"), materialPR(2, "task-b"), materialPR(3, "task-c")},
		Comments: []domain.LadoRuleMaterialComment{
			inlineComment(1, "task-a", "c1", "x.go", "Use internal/errors."),
		},
		// The lint failures of two tasks let the run call the agent at all.
		Failures: []domain.LadoRuleMaterialFailure{
			commandFailure(t, 2, "task-b", "lint"), commandFailure(t, 3, "task-c", "lint"),
		},
	}
	mixed := withSignals(errorsRule, reviewKey(1, "c1"), verifyKey(2, "lint"))
	f.runner.reply = script(draftReply(t, mixed), holdAll(t, "use-internal-errors"))

	run := runOnce(t, f, domain.LadoRuleRunManual)
	assertRefused(t, f, run, "use-internal-errors", domain.LadoRuleRefusedTooFewTasks, 1)
}

func TestRunDropsRefutedCandidate(t *testing.T) {
	f := newFixture(t)
	repeatedComments(f)
	second := workerCase(domain.LadoRuleCandidate{Key: "small-functions", Name: "작은 함수", Instruction: "함수를 작게 둔다.",
		Signals: []string{reviewKey(1, "c1"), reviewKey(2, "c2")}})
	f.runner.reply = script(draftReply(t, errorsRule, second), func(prompt string) string {
		switch lensOf(prompt) {
		case domain.LadoRuleLensFalsePositive:
			return verdictsReply(t,
				critiqueVerdict{Key: "use-internal-errors", Verdict: domain.LadoRuleVerdictRefute, Reason: "오탐이 많다"},
				critiqueVerdict{Key: "small-functions", Verdict: domain.LadoRuleVerdictHold, Reason: "ok"})
		case domain.LadoRuleLensCheckable:
			if strings.Contains(prompt, `"key": "use-internal-errors"`) {
				t.Error("the checkable lens judged a candidate an earlier lens refuted")
			}
			// No verdict for small-functions: it counts as refuted.
			return verdictsReply(t)
		}
		return holdAll(t, "use-internal-errors", "small-functions")(prompt)
	})

	run := runOnce(t, f, domain.LadoRuleRunManual)

	if run.State != domain.LadoRuleRunDone || run.Proposed != 0 || run.Candidates != 2 || run.Calls != 5 {
		t.Fatalf("run = %+v", run)
	}
	if got := len(f.store.stored()); got != 0 {
		t.Fatalf("proposals = %d, want 0", got)
	}
	want := []domain.LadoRuleRefutedCandidate{
		{Key: "use-internal-errors", Name: errorsRule.Name, Lens: domain.LadoRuleLensFalsePositive, Reason: "오탐이 많다"},
		{Key: "small-functions", Name: "작은 함수", Lens: domain.LadoRuleLensCheckable, Reason: reasonNoVerdict},
	}
	if !slices.Equal(run.Refuted, want) {
		t.Fatalf("refuted = %+v, want %+v", run.Refuted, want)
	}
}

func TestRunDoesNotReproposeRejected(t *testing.T) {
	f := newFixture(t)
	repeatedComments(f)
	// An earlier proposal the developer rejected, with evidence of its own.
	rejected := domain.LadoRuleProposal{ID: "prop-old", ProjectID: testProject, Kind: domain.LadoRuleProposalAdd,
		State: domain.LadoRuleProposalRejected, Key: "use-internal-errors", Scope: domain.LadoScopeProject,
		ScopeID: string(testProject), Name: "오류 패키지 규칙", Instruction: "internal/errors 만 쓴다.",
		Enforcement: domain.LadoEnforcementPrompt, DecisionReason: "린트가 이미 잡는다",
		Evidence: []domain.LadoRuleEvidence{{Kind: domain.LadoRuleEvidenceReviewComment, SignalKey: reviewKey(9, "old")}}}
	f.store.proposals = append(f.store.proposals, rejected)
	other := workerCase(domain.LadoRuleCandidate{Key: "wrap-errors", Name: "오류를 감싼다", Instruction: "오류에 맥락을 붙인다.",
		Signals: []string{reviewKey(1, "c1"), reviewKey(2, "c2")}})
	f.runner.reply = script(draftReply(t, errorsRule, other), func(prompt string) string {
		if lensOf(prompt) == domain.LadoRuleLensCheckable {
			return verdictsReply(t, critiqueVerdict{Key: "wrap-errors", Verdict: domain.LadoRuleVerdictRefute, Reason: "거절된 규칙과 같다"})
		}
		return holdAll(t, "wrap-errors")(prompt)
	})

	run := runOnce(t, f, domain.LadoRuleRunManual)

	assertRefused(t, f, run, "use-internal-errors", domain.LadoRuleRefusedDuplicateKey, 5)
	for _, call := range []int{1, 5} {
		prompt := f.runner.prompt(call)
		for _, want := range []string{"use-internal-errors", "오류 패키지 규칙", "린트가 이미 잡는다", "DATA REJECTED"} {
			if !strings.Contains(prompt, want) {
				t.Fatalf("prompt of call %d lacks %q:\n%s", call, want, prompt)
			}
		}
	}
	if strings.Contains(f.runner.prompt(3), "DATA REJECTED") {
		t.Fatal("the prevents lens read the rejected proposals")
	}
}

func TestRunKeepsGoingOnDuplicateKey(t *testing.T) {
	f := newFixture(t)
	repeatedComments(f)
	other := workerCase(domain.LadoRuleCandidate{Key: "wrap-errors", Name: "오류를 감싼다", Instruction: "오류에 맥락을 붙인다.",
		Signals: []string{reviewKey(1, "c1"), reviewKey(2, "c2")}})
	// Another writer takes the first key between the check and the insert.
	f.store.insertErr = func(p domain.LadoRuleProposal) error {
		if p.Key == "use-internal-errors" {
			return fmt.Errorf("%w: %s", domain.ErrLadoRuleProposalDuplicateKey, p.Key)
		}
		return nil
	}
	f.runner.reply = script(draftReply(t, errorsRule, other), holdAll(t, "use-internal-errors", "wrap-errors"))

	run := runOnce(t, f, domain.LadoRuleRunManual)

	if run.State != domain.LadoRuleRunDone || run.Proposed != 1 || run.Calls != 5 {
		t.Fatalf("run = %+v, want done with 1 proposal", run)
	}
	want := []domain.LadoRuleRefutedCandidate{{Key: "use-internal-errors", Name: errorsRule.Name, Reason: domain.LadoRuleRefusedDuplicateKey}}
	if !slices.Equal(run.Refuted, want) {
		t.Fatalf("refuted = %+v, want %+v", run.Refuted, want)
	}
	if p := f.store.stored(); len(p) != 1 || p[0].Key != "wrap-errors" {
		t.Fatalf("proposals = %+v, want wrap-errors", p)
	}
}

func TestRunNoNewSignals(t *testing.T) {
	f := newFixture(t)
	repeatedComments(f)
	f.runner.reply = script(draftReply(t, errorsRule), func(string) string {
		return verdictsReply(t, critiqueVerdict{Key: "use-internal-errors", Verdict: domain.LadoRuleVerdictRefute, Reason: "no"})
	})
	first := runOnce(t, f, domain.LadoRuleRunSchedule)
	if first.State != domain.LadoRuleRunDone || first.Proposed != 0 || first.Calls != 2 {
		t.Fatalf("first run = %+v, want done without a proposal", first)
	}

	// The observer sees the comments again: new times and rows, same ids.
	m := f.store.materials[testProject]
	slices.Reverse(m.Comments)
	for i := range m.Comments {
		m.Comments[i].CreatedAt = m.Comments[i].CreatedAt.Add(time.Hour)
	}
	f.store.materials[testProject] = m
	f.now = f.now.Add(7 * 24 * time.Hour)

	second := runOnce(t, f, domain.LadoRuleRunSchedule)
	if second.State != domain.LadoRuleRunNothingToDo || second.Reason != domain.LadoRuleRunReasonNoNewSignals ||
		second.Calls != 0 || second.SignalsSHA256 != first.SignalsSHA256 {
		t.Fatalf("second run = %+v, want nothing_to_do no_new_signals with the same hash", second)
	}
	if got := f.runner.calls(); got != 2 {
		t.Fatalf("runner calls = %d, want the first run's 2", got)
	}

	// A new signal makes the next scheduled run judge again.
	m.PRs = append(m.PRs, materialPR(3, "task-c"))
	m.Comments = append(m.Comments, inlineComment(3, "task-c", "c3", "z.go", "Use internal/errors."))
	f.store.materials[testProject] = m
	if third := runOnce(t, f, domain.LadoRuleRunSchedule); third.Calls == 0 {
		t.Fatalf("third run = %+v, want agent calls for the new signal", third)
	}

	// A run by hand judges the same signals again.
	before := f.runner.calls()
	if manual := runOnce(t, f, domain.LadoRuleRunManual); manual.Calls == 0 || f.runner.calls() == before {
		t.Fatalf("manual run = %+v, want agent calls", manual)
	}
}

func TestRunRetriesAfterFailedRun(t *testing.T) {
	f := newFixture(t)
	repeatedComments(f)
	f.runner.reply = func(int, string) (string, error) { return "", context.DeadlineExceeded }
	failed := runOnce(t, f, domain.LadoRuleRunSchedule)
	if failed.State != domain.LadoRuleRunFailed || failed.Calls != 1 || failed.Error == "" {
		t.Fatalf("failed run = %+v", failed)
	}

	f.runner.prompts = nil
	f.runner.reply = script(draftReply(t, errorsRule), holdAll(t, "use-internal-errors"))
	retry := runOnce(t, f, domain.LadoRuleRunSchedule)
	if retry.State != domain.LadoRuleRunDone || retry.Proposed != 1 || f.runner.calls() != 5 {
		t.Fatalf("retry = %+v after %d calls, want a proposal from the same signals", retry, f.runner.calls())
	}

	// Its evidence is spent: the next run of the same materials has none left.
	next := runOnce(t, f, domain.LadoRuleRunSchedule)
	if next.Signals != 0 || next.Reason != domain.LadoRuleRunReasonTooFewPRs {
		t.Fatalf("next run = %+v, want too_few_prs once the evidence is cited", next)
	}
}

func TestRunRefusesUnsupportedAgent(t *testing.T) {
	f := newFixture(t)
	f.svc.deps.Agent = fakeAgents{harness: "amp"}
	repeatedComments(f)
	run := runOnce(t, f, domain.LadoRuleRunManual)
	if run.State != domain.LadoRuleRunFailed || run.Reason != domain.LadoRuleRunReasonAgentUnsupported || f.runner.calls() != 0 {
		t.Fatalf("run = %+v", run)
	}
}

func TestRunRecordsHitsOfActiveUserRules(t *testing.T) {
	builtin := userRule("lado-builtin", "Builtin")
	builtin.Builtin = true
	archived := userRule("lado-rule-archived", "Archived")
	archived.ArchivedAt = time.Unix(10, 0)
	f := newFixture(t, userRule("lado-rule-known", "Known"), builtin, archived)
	repeatedComments(f)
	draft := draftOutput{Candidates: []domain.LadoRuleCandidate{}, Hits: []draftHit{
		{RuleID: "lado-rule-known", Signals: []string{reviewKey(1, "c1")}},
		{RuleID: "lado-builtin", Signals: []string{reviewKey(1, "c1")}},
		{RuleID: "lado-rule-archived", Signals: []string{reviewKey(1, "c1")}},
		{RuleID: "lado-rule-other", Signals: []string{"review:unknown"}},
	}}
	f.runner.reply = func(int, string) (string, error) {
		return mustJSON(t, draft), nil
	}
	run := runOnce(t, f, domain.LadoRuleRunManual)
	if run.State != domain.LadoRuleRunDone || run.Calls != 1 {
		t.Fatalf("run = %+v, want done after the draft alone", run)
	}
	if len(f.store.hits) != 1 || f.store.hits["lado-rule-known"].HitCount != 1 {
		t.Fatalf("hits = %+v, want the active user rule only", f.store.hits)
	}
}

func TestRunFailsOnUnreadableReply(t *testing.T) {
	f := newFixture(t)
	repeatedComments(f)
	f.runner.reply = func(int, string) (string, error) { return "I could not decide.", nil }
	run := runOnce(t, f, domain.LadoRuleRunManual)
	if run.State != domain.LadoRuleRunFailed || !strings.Contains(run.Error, errBadOutput.Error()) {
		t.Fatalf("run = %+v", run)
	}
}

func TestCollectSignalsReadsFailures(t *testing.T) {
	exit := 2
	checks, err := domain.NewLadoVerifyItem(domain.LadoVerifyRequiredChecks, domain.LadoVerifyFail, domain.LadoCodeChecksFailed,
		domain.LadoRequiredChecksDetails{Checks: []domain.LadoVerifyCheck{
			{Name: "ci-ok", Status: string(domain.PRCheckFailed), Required: true},
			{Name: "optional", Status: string(domain.PRCheckFailed)},
		}})
	if err != nil {
		t.Fatal(err)
	}
	commands, err := domain.NewLadoVerifyItem(domain.LadoVerifyCommands, domain.LadoVerifyFail, domain.LadoCodeCommandTimedOut,
		domain.LadoCommandsDetails{Runs: []domain.LadoVerifyCommandRun{{Name: "test", Status: string(domain.LadoCheckRunTimedOut), ExitCode: &exit}}})
	if err != nil {
		t.Fatal(err)
	}
	paths, err := domain.NewLadoVerifyItem(domain.LadoVerifyPaths, domain.LadoVerifyFail, domain.LadoCodeProtectedPath,
		domain.LadoPathsDetails{Protected: []string{".github/ci.yml"}})
	if err != nil {
		t.Fatal(err)
	}
	review, err := domain.NewLadoVerifyItem(domain.LadoVerifyReview, domain.LadoVerifyFail, domain.LadoCodeChangesRequested, domain.LadoReviewDetails{})
	if err != nil {
		t.Fatal(err)
	}
	content, err := domain.LadoVerification{PRURL: prURL(1), HeadSHA: "abc", Items: []domain.LadoVerifyItem{checks, commands, paths, review}}.Content()
	if err != nil {
		t.Fatal(err)
	}
	failure := domain.LadoRuleMaterialFailure{PRURL: prURL(1), TaskID: "task-a", Content: content}
	work := collectSignals(domain.LadoRuleMaterials{Failures: []domain.LadoRuleMaterialFailure{failure, failure}})
	var keys []string
	for _, e := range work {
		keys = append(keys, e.SignalKey)
		if e.TaskID != "task-a" || e.Kind != domain.LadoRuleEvidenceVerifyFailure || e.Excerpt == "" {
			t.Fatalf("evidence = %+v", e)
		}
	}
	want := []string{
		domain.LadoRuleVerifySignalKey(prURL(1), domain.LadoVerifyRequiredChecks, "ci-ok"),
		domain.LadoRuleVerifySignalKey(prURL(1), domain.LadoVerifyCommands, "test"),
		domain.LadoRuleVerifySignalKey(prURL(1), domain.LadoVerifyPaths, domain.LadoCodeProtectedPath),
	}
	if !slices.Equal(keys, want) {
		t.Fatalf("keys = %v, want %v", keys, want)
	}
}

func TestCutToSizeKeepsRepeatingSignalsFirst(t *testing.T) {
	long := strings.Repeat("x", 500)
	work := []domain.LadoRuleEvidence{
		{Kind: domain.LadoRuleEvidenceReviewComment, SignalKey: "lonely", TaskID: "task-z", Excerpt: long},
		{Kind: domain.LadoRuleEvidenceReviewComment, SignalKey: "a", TaskID: "task-a", File: "x.go", Excerpt: long},
		{Kind: domain.LadoRuleEvidenceReviewComment, SignalKey: "b", TaskID: "task-b", File: "y.go", Excerpt: long},
	}
	cut, err := cutToSize(prioritized(work), 1300)
	if err != nil {
		t.Fatal(err)
	}
	if got := signalKeys(cut); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("cut = %v, want the repeating signals", got)
	}
}

func TestParseReply(t *testing.T) {
	var out critiqueOutput
	for _, reply := range []string{
		`{"verdicts":[{"key":"k","verdict":"hold"}]}`,
		"```json\n{\"verdicts\":[{\"key\":\"k\",\"verdict\":\"hold\"}]}\n```",
		"Sure.\n{\"verdicts\":[{\"key\":\"k\",\"verdict\":\"hold\"}]}\nDone.",
	} {
		out = critiqueOutput{}
		if err := parseReply(reply, &out); err != nil || len(out.Verdicts) != 1 {
			t.Fatalf("parseReply(%q) = %v, %+v", reply, err, out)
		}
	}
	if err := parseReply("no json", &out); !errors.Is(err, errBadOutput) {
		t.Fatalf("err = %v, want errBadOutput", err)
	}
}

func withSignals(c domain.LadoRuleCandidate, signals ...string) domain.LadoRuleCandidate {
	c.Signals = signals
	return c
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestRunExcludesSignalsOfOldProposals: a signal an old proposal cites stays
// out even when newer proposals push it past the list limit, so the run asks
// the agent nothing.
func TestRunExcludesSignalsOfOldProposals(t *testing.T) {
	f := newFixture(t)
	repeatedComments(f)
	old := domain.LadoRuleProposal{ID: "prop-old", ProjectID: testProject, Kind: domain.LadoRuleProposalAdd,
		State: domain.LadoRuleProposalApproved, Key: "use-internal-errors", Scope: domain.LadoScopeProject,
		ScopeID: string(testProject), Name: "old", Instruction: "old", Enforcement: domain.LadoEnforcementPrompt,
		Evidence: []domain.LadoRuleEvidence{
			{Kind: domain.LadoRuleEvidenceReviewComment, SignalKey: reviewKey(1, "c1")},
			{Kind: domain.LadoRuleEvidenceReviewComment, SignalKey: reviewKey(2, "c2")},
		}}
	f.store.proposals = append(f.store.proposals, old)
	for i := range domain.LadoRuleProposalListMax {
		f.store.proposals = append(f.store.proposals, domain.LadoRuleProposal{ID: domain.LadoRuleProposalID(fmt.Sprintf("prop-%d", i)),
			ProjectID: testProject, Kind: domain.LadoRuleProposalAdd, State: domain.LadoRuleProposalRejected, Key: fmt.Sprintf("other-%d", i)})
	}

	run := runOnce(t, f, domain.LadoRuleRunManual)

	if run.State != domain.LadoRuleRunNothingToDo || run.Reason != domain.LadoRuleRunReasonTooFewPRs || f.runner.calls() != 0 {
		t.Fatalf("run = %+v, runner calls %d; want too_few_prs and none", run, f.runner.calls())
	}
}

func draftJSON(t *testing.T, out draftOutput) string {
	t.Helper()
	if out.Hits == nil {
		out.Hits = []draftHit{}
	}
	data, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func everyRun(draft string, critique func(prompt string) string) func(int, string) (string, error) {
	return func(_ int, prompt string) (string, error) {
		if lensOf(prompt) == "" {
			return draft, nil
		}
		return critique(prompt), nil
	}
}

func noticesWithPrefix(f *fixture, prefix string) []domain.LadoOrchestratorNotice {
	var out []domain.LadoOrchestratorNotice
	for _, n := range f.notices.notices {
		if strings.HasPrefix(n.Key, prefix) {
			out = append(out, n)
		}
	}
	return out
}

func correctionMessage(id string, task domain.LadoTaskID, at time.Time, text string) domain.LadoRuleConversationMessage {
	return domain.LadoRuleConversationMessage{ID: id, ConversationID: "conv-" + id, TaskID: task, Text: text, CreatedAt: at}
}

func TestRunRefusesWeakCase(t *testing.T) {
	noCase := errorsRule
	noCase.Case = domain.LadoRuleFailureCase{Asked: "고친다"}
	unjustified := errorsRule
	unjustified.Means, unjustified.Change = domain.LadoRuleMeansToolChange, "린트 규칙을 더한다"
	unjustified.RuledOut = []domain.LadoRuleRuledOut{{Means: domain.LadoRuleMeansToolGate, Why: "도구 호출로는 알 수 없다"}}
	cases := map[string]struct {
		reply  draftOutput
		reason string
	}{
		"a case without what was done": {draftOutput{Candidates: []domain.LadoRuleCandidate{noCase}}, domain.LadoRuleRefusedInvalidCase},
		"a stronger means without a reason": {
			draftOutput{Candidates: []domain.LadoRuleCandidate{unjustified}}, domain.LadoRuleRefusedMeansUnjustified,
		},
		"an instruction for signals of a broken rule": {draftOutput{
			Candidates: []domain.LadoRuleCandidate{errorsRule},
			Hits:       []draftHit{{RuleID: "lado-rule-known", Signals: []string{reviewKey(1, "c1")}}},
		}, domain.LadoRuleRefusedInstructionFailed},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, userRule("lado-rule-known", "Known"))
			repeatedComments(f)
			f.runner.reply = script(draftJSON(t, tc.reply), holdAll(t, "use-internal-errors"))

			run := runOnce(t, f, domain.LadoRuleRunManual)
			assertRefused(t, f, run, "use-internal-errors", tc.reason, 1)
		})
	}
}

func TestRunStrongestLensRefuses(t *testing.T) {
	f := newFixture(t)
	repeatedComments(f)
	f.runner.reply = script(draftReply(t, errorsRule), func(prompt string) string {
		if lensOf(prompt) == domain.LadoRuleLensStrongest {
			if !strings.Contains(prompt, "DATA MEANS") {
				t.Error("the strongest lens got no means guide")
			}
			return verdictsReply(t, critiqueVerdict{Key: "use-internal-errors", Verdict: domain.LadoRuleVerdictRefute, Reason: "린트로 막는다"})
		}
		return holdAll(t, "use-internal-errors")(prompt)
	})

	run := runOnce(t, f, domain.LadoRuleRunManual)

	assertRefused(t, f, run, "use-internal-errors", "린트로 막는다", 2)
	if got := noticesWithPrefix(f, proposedNoticeKey); len(got) != 0 {
		t.Fatalf("proposal notices = %+v, want none for a run without proposals", got)
	}
}

func TestRunProposalKinds(t *testing.T) {
	f := newFixture(t)
	repeatedComments(f)
	orchestrator := workerCase(domain.LadoRuleCandidate{Key: "orchestrator-waits", Name: "오케스트레이터가 기다린다",
		Instruction: "검증이 끝난 뒤 보고한다.", Signals: errorsRule.Signals})
	orchestrator.Role = domain.LadoRuleRoleOrchestrator
	gate := domain.LadoRuleCandidate{Key: "gate-errors", Name: "오류 패키지 검사", Signals: errorsRule.Signals,
		Instruction: "fmt.Errorf 대신 internal/errors 를 쓴다.",
		Role:        domain.LadoRuleRoleWorker, Means: domain.LadoRuleMeansToolGate, Change: "편집 도구 훅에 검사를 더한다",
		Case: errorsRule.Case,
		Check: domain.LadoRuleCheck{Input: "편집할 Go 파일", Decides: "fmt.Errorf 를 쓰는가",
			Blocks: "return fmt.Errorf(\"x\")", Allows: "return errors.Errorf(\"x\")"}}
	f.runner.reply = script(draftReply(t, errorsRule, orchestrator, gate),
		holdAll(t, "use-internal-errors", "orchestrator-waits", "gate-errors"))

	run := runOnce(t, f, domain.LadoRuleRunManual)

	if run.State != domain.LadoRuleRunDone || run.Proposed != 3 {
		t.Fatalf("run = %+v, want 3 proposals", run)
	}
	byKey := map[string]domain.LadoRuleProposal{}
	for _, p := range f.store.stored() {
		byKey[p.Key] = p
	}
	if p := byKey["use-internal-errors"]; p.Kind != domain.LadoRuleProposalAdd || p.Enforcement != domain.LadoEnforcementPrompt ||
		p.Means != domain.LadoRuleMeansInstruction || p.Role != domain.LadoRuleRoleWorker || p.Case.Did == "" || len(p.RuledOut) != 5 {
		t.Fatalf("worker instruction = %+v, want an add proposal with its case", p)
	}
	if p := byKey["orchestrator-waits"]; p.Kind != domain.LadoRuleProposalIssue || p.Enforcement != "" {
		t.Fatalf("orchestrator instruction = %+v, want an issue proposal", p)
	}
	if p := byKey["gate-errors"]; p.Kind != domain.LadoRuleProposalIssue || p.Means != domain.LadoRuleMeansToolGate ||
		p.Check.Blocks == "" || p.Change == "" || p.Instruction != "" {
		t.Fatalf("tool gate = %+v, want an issue proposal with its check and no instruction", p)
	}
	for i := 2; i <= f.runner.calls(); i++ {
		if strings.Contains(f.runner.prompt(i), "fmt.Errorf 대신") {
			t.Fatalf("critique %d got the tool gate's unused instruction", i)
		}
	}
	notices := noticesWithPrefix(f, proposedNoticeKey)
	if len(notices) != 1 || notices[0].Key != proposedNoticeKey+string(run.ID) ||
		!strings.HasPrefix(notices[0].Text, domain.LadoNoticePrefix) || !strings.Contains(notices[0].Text, "3") ||
		!strings.Contains(notices[0].Text, "오류 패키지 검사") {
		t.Fatalf("proposal notices = %+v, want one naming the proposals", notices)
	}
}

func TestRunReadsCorrections(t *testing.T) {
	f := newFixture(t)
	repeatedComments(f)
	first := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	f.store.messages[testProject] = []domain.LadoRuleConversationMessage{
		correctionMessage("m1", "task-a", first,
			"그 파일 말고 설정 파일을 고치라고 했잖아요. dev@example.com 에는 알리지 마세요.\n> 인용한 이전 답\n```\ncode in a fence\n```"),
		correctionMessage("m2", "task-a", first.Add(48*time.Hour), "이미 말했듯 설정 파일만 고쳐야 합니다. password: notreal"),
		correctionMessage("m3", "task-b", first.Add(time.Hour), domain.LadoNoticePrefix+"규칙 제안 1건이 승인을 기다립니다"),
		correctionMessage("m4", "task-b", first.Add(2*time.Hour), "/clear the whole chat now"),
		correctionMessage("m5", "task-b", first.Add(3*time.Hour), "네"),
	}
	corrections := []string{domain.LadoRuleCorrectionSignalKey("m1"), domain.LadoRuleCorrectionSignalKey("m2")}
	fromCorrections := workerCase(domain.LadoRuleCandidate{Key: "edit-the-asked-file", Name: "요청한 파일을 고친다",
		Instruction: "요청에 적힌 파일만 고친다.", Signals: corrections})
	quoting := workerCase(domain.LadoRuleCandidate{Key: "quoting", Name: "옮긴 초안",
		Instruction: "그 파일 말고 설정 파일을 고치라고 했잖아요.", Signals: corrections})
	oneDay := workerCase(domain.LadoRuleCandidate{Key: "one-day", Name: "하루 교정",
		Instruction: "한 번 지적된 것을 고친다.", Signals: corrections[:1]})
	f.runner.reply = script(draftReply(t, fromCorrections, quoting, oneDay), holdAll(t, "edit-the-asked-file"))

	run := runOnce(t, f, domain.LadoRuleRunManual)

	if run.State != domain.LadoRuleRunDone || run.Proposed != 1 || run.Corrections == nil || *run.Corrections != 2 || run.Signals != 4 {
		t.Fatalf("run = %+v, want 1 proposal from 2 corrections among 4 signals", run)
	}
	draft := f.runner.prompt(1)
	for _, want := range append([]string{"[EMAIL]", "[REDACTED]", "2026-12-1"}, corrections...) {
		if !strings.Contains(draft, want) {
			t.Fatalf("draft prompt lacks %q:\n%s", want, draft)
		}
	}
	for _, leak := range []string{"dev@example.com", "notreal", "인용한 이전 답", "code in a fence", "승인을 기다립니다", "/clear", `"text": "네"`} {
		if strings.Contains(draft, leak) {
			t.Fatalf("draft prompt holds %q:\n%s", leak, draft)
		}
	}
	reasons := map[string]string{}
	for _, r := range run.Refuted {
		reasons[r.Key] = r.Reason
	}
	if reasons["quoting"] != domain.LadoRuleRefusedQuotesCorrection || reasons["one-day"] != domain.LadoRuleRefusedTooFewTasks {
		t.Fatalf("refuted = %+v, want quoting refused for the quote and one-day for one day", run.Refuted)
	}
	if p := f.store.stored(); len(p) != 1 || p[0].Key != "edit-the-asked-file" || len(p[0].Evidence) != 2 {
		t.Fatalf("proposals = %+v", p)
	}
}

// legacyProposal is a pending add proposal made before cases and means,
// citing review comments of two tasks.
func legacyProposal(i int) domain.LadoRuleProposal {
	id := fmt.Sprintf("legacy-%02d", i)
	evidence := func(pr int, task domain.LadoTaskID) domain.LadoRuleEvidence {
		return domain.LadoRuleEvidence{Kind: domain.LadoRuleEvidenceReviewComment, SignalKey: reviewKey(pr, id),
			TaskID: task, PRURL: prURL(pr), File: "old.go", Line: 1, Excerpt: "예전 지적 " + id}
	}
	return domain.LadoRuleProposal{ID: domain.LadoRuleProposalID(id), ProjectID: testProject, Kind: domain.LadoRuleProposalAdd,
		State: domain.LadoRuleProposalPending, Key: id, Scope: domain.LadoScopeProject, ScopeID: string(testProject),
		Name: "예전 초안 " + id, Instruction: "예전 지시 " + id, Enforcement: domain.LadoEnforcementPrompt,
		Evidence:  []domain.LadoRuleEvidence{evidence(100+2*i, domain.LadoTaskID(id+"-a")), evidence(101+2*i, domain.LadoTaskID(id+"-b"))},
		CreatedAt: time.Date(2026, 11, 1, i, 0, 0, 0, time.UTC)}
}

func TestRunRejudgesLegacyProposals(t *testing.T) {
	f := newFixture(t)
	repeatedComments(f)
	var legacy []domain.LadoRuleProposal
	for i := range 14 {
		legacy = append(legacy, legacyProposal(i))
	}
	f.store.proposals = append(f.store.proposals, legacy...)
	out := draftOutput{}
	keys := []string{}
	for i := range 4 {
		key := fmt.Sprintf("new-%d", i)
		keys = append(keys, key)
		out.Candidates = append(out.Candidates, workerCase(domain.LadoRuleCandidate{Key: key, Name: "새 초안 " + key,
			Instruction: "새 지시 " + key, Signals: errorsRule.Signals}))
	}
	for i, p := range legacy {
		if i%2 == 1 {
			out.Dismissals = append(out.Dismissals, draftDismissal{Proposal: p.ID, Reason: "같은 실패가 아니다"})
			continue
		}
		key := p.Key
		if i == 0 {
			key = "renamed-legacy"
		}
		keys = append(keys, key)
		out.Candidates = append(out.Candidates, workerCase(domain.LadoRuleCandidate{Key: key, Name: "다시 쓴 " + p.Key,
			Instruction: "다시 쓴 지시 " + p.Key, Signals: []string{p.Evidence[0].SignalKey, p.Evidence[1].SignalKey}, Rejudges: p.ID}))
	}
	f.runner.reply = script(draftJSON(t, out), holdAll(t, keys...))

	run := runOnce(t, f, domain.LadoRuleRunSchedule)

	settings := domain.DefaultLadoRuleProposalSettings()
	if run.State != domain.LadoRuleRunDone || run.Rejudged != 14 || run.Proposed != settings.MaxCandidates+7 || run.Calls != 5 {
		t.Fatalf("run = %+v, want 14 judged again and %d new plus 7 replaced", run, settings.MaxCandidates)
	}
	if !strings.Contains(f.runner.prompt(1), "DATA REJUDGE") || !strings.Contains(f.runner.prompt(1), "legacy-13") {
		t.Fatal("the draft prompt lacks the proposals to judge again")
	}
	reasons := map[string]int{}
	pending := 0
	for _, p := range f.store.stored() {
		switch {
		case strings.HasPrefix(string(p.ID), "legacy-"):
			if p.State != domain.LadoRuleProposalSuperseded {
				t.Fatalf("legacy proposal %s is %s, want superseded", p.ID, p.State)
			}
			reasons[p.DecisionReason]++
		case p.State == domain.LadoRuleProposalPending:
			if p.NeedsRejudge() {
				t.Fatalf("proposal %+v still needs judging again", p)
			}
			pending++
		}
	}
	if reasons[domain.LadoRuleSupersededReplaced] != 7 || reasons[domain.LadoRuleSupersededRefuted] != 7 || pending != settings.MaxCandidates+7 {
		t.Fatalf("reasons = %v, pending = %d", reasons, pending)
	}
	over := 0
	for _, r := range run.Refuted {
		if r.Reason == domain.LadoRuleRefusedOverLimit {
			over++
		}
	}
	if over != 1 {
		t.Fatalf("refuted = %+v, want only the fourth new candidate over the limit", run.Refuted)
	}
	if got := noticesWithPrefix(f, proposedNoticeKey); len(got) != 1 {
		t.Fatalf("proposal notices = %+v, want one", got)
	}
}

func TestRunClosesUnansweredRejudge(t *testing.T) {
	f := newFixture(t)
	repeatedComments(f)
	old := legacyProposal(0)
	old.Evidence = collectSignals(f.store.materials[testProject])
	f.store.proposals = append(f.store.proposals, old)
	attempts := func() (domain.LadoRuleProposal, int) {
		for _, p := range f.store.stored() {
			if p.ID == old.ID {
				return p, p.RejudgeAttempts
			}
		}
		t.Fatal("the legacy proposal is gone")
		return domain.LadoRuleProposal{}, 0
	}

	f.runner.reply = func(int, string) (string, error) { return "", context.DeadlineExceeded }
	if run := runOnce(t, f, domain.LadoRuleRunManual); run.State != domain.LadoRuleRunFailed || run.Signals != 0 {
		t.Fatalf("failed run = %+v, want a failed run that judged the legacy proposal", run)
	}
	if _, n := attempts(); n != 0 {
		t.Fatalf("attempts after a failed call = %d, want 0", n)
	}
	f.runner.reply = everyRun(draftReply(t), holdAll(t))
	if run := runOnce(t, f, domain.LadoRuleRunManual); run.State != domain.LadoRuleRunDone || run.Rejudged != 1 {
		t.Fatalf("first unanswered run = %+v", run)
	}
	if p, n := attempts(); n != 1 || p.State != domain.LadoRuleProposalPending {
		t.Fatalf("after one unanswered run = %+v, want pending with one attempt", p)
	}
	runOnce(t, f, domain.LadoRuleRunManual)
	if p, _ := attempts(); p.State != domain.LadoRuleProposalSuperseded || p.DecisionReason != domain.LadoRuleSupersededRejudgeUnanswered {
		t.Fatalf("after two unanswered runs = %+v, want superseded rejudge_unanswered", p)
	}

	f.runner.reply = everyRun(draftReply(t, errorsRule), holdAll(t, "use-internal-errors"))
	if run := runOnce(t, f, domain.LadoRuleRunManual); run.Signals != 2 || run.Proposed != 1 || run.Rejudged != 0 {
		t.Fatalf("next run = %+v, want the closed proposal's signals back as material", run)
	}
}

func TestRunReadsChatsAfterNoticeSent(t *testing.T) {
	f := newFixture(t)
	repeatedComments(f)
	first := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	f.store.messages[testProject] = []domain.LadoRuleConversationMessage{
		correctionMessage("m1", "task-a", first, "그 파일 말고 설정 파일을 고치세요."),
		correctionMessage("m2", "task-b", first.Add(48*time.Hour), "이미 말했듯 설정 파일만 고칩니다."),
	}
	f.runner.reply = everyRun(draftReply(t), holdAll(t))
	prefix := conversationsNoticePrefix(testProject)
	lastDraft := func() string { return f.runner.prompt(f.runner.calls()) }

	run := runOnce(t, f, domain.LadoRuleRunSchedule)
	if run.Corrections != nil || run.Calls != 1 || strings.Contains(lastDraft(), "설정 파일") {
		t.Fatalf("run before the notice = %+v, want no chats read", run)
	}
	notices := noticesWithPrefix(f, prefix)
	if len(notices) != 1 || notices[0].Key != prefix+string(run.ID) || !strings.HasPrefix(notices[0].Text, domain.LadoNoticePrefix) {
		t.Fatalf("conversation notices = %+v, want one for the run", notices)
	}

	if run := runOnce(t, f, domain.LadoRuleRunSchedule); run.Corrections != nil || len(noticesWithPrefix(f, prefix)) != 1 {
		t.Fatalf("run while the notice waits = %+v, want no chats and no second notice", run)
	}

	f.notices.notices[0].DroppedAt = f.now
	if run := runOnce(t, f, domain.LadoRuleRunSchedule); run.Corrections != nil || len(noticesWithPrefix(f, prefix)) != 2 {
		t.Fatalf("run after the notice was dropped = %+v, want no chats and a new notice", run)
	}

	f.notices.notices[len(f.notices.notices)-1].SentAt = f.now
	run = runOnce(t, f, domain.LadoRuleRunSchedule)
	if run.Corrections == nil || *run.Corrections != 2 || !strings.Contains(lastDraft(), "설정 파일") {
		t.Fatalf("run after the notice was sent = %+v, want the chats read", run)
	}

	manual := newFixture(t)
	repeatedComments(manual)
	manual.store.messages = f.store.messages
	manual.runner.reply = everyRun(draftReply(t), holdAll(t))
	if run := runOnce(t, manual, domain.LadoRuleRunManual); run.Corrections == nil || *run.Corrections != 2 ||
		len(noticesWithPrefix(manual, prefix)) != 0 {
		t.Fatalf("manual run = %+v, want the chats read at once without a notice", run)
	}
}
