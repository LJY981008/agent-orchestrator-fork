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

var errorsRule = domain.LadoRuleCandidate{
	Key:          "Use Internal Errors",
	Name:         "internal/errors 를 쓴다",
	Category:     "code",
	Instruction:  "새 Go 코드의 오류는 internal/errors 로 만든다.",
	Rationale:    "두 작업에서 같은 지적",
	Signals:      []string{reviewKey(1, "c1"), reviewKey(2, "c2")},
	RelatedRules: []domain.LadoRuleID{"lado-rule-known", "lado-rule-missing"},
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

	if run.State != domain.LadoRuleRunDone || run.Proposed != 1 || run.Candidates != 1 || run.Calls != 4 {
		t.Fatalf("run = %+v, want done with 1 proposal of 1 candidate in 4 calls", run)
	}
	if got := f.runner.calls(); got != 4 {
		t.Fatalf("runner calls = %d, want 4 (1 draft + 3 critiques)", got)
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
	if len(p.Critiques) != 3 {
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
	for i := 1; i <= 4; i++ {
		if f.runner.systems[i-1] != systemPrompt || f.runner.models[i-1] != "plan-model" {
			t.Fatalf("call %d: system or model not the plan stage's", i)
		}
	}
	if draft := f.runner.prompt(1); !strings.Contains(draft, reviewKey(1, "c1")) || !strings.Contains(draft, "Korean") {
		t.Fatalf("draft prompt lacks the signals or the language:\n%s", draft)
	}
	if lensOf(f.runner.prompt(2)) != domain.LadoRuleLensPrevents || lensOf(f.runner.prompt(4)) != domain.LadoRuleLensCheckable {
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
	second := domain.LadoRuleCandidate{Key: "small-functions", Name: "작은 함수", Instruction: "함수를 작게 둔다.",
		Signals: []string{reviewKey(1, "c1"), reviewKey(2, "c2")}}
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

	if run.State != domain.LadoRuleRunDone || run.Proposed != 0 || run.Candidates != 2 || run.Calls != 4 {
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
	other := domain.LadoRuleCandidate{Key: "wrap-errors", Name: "오류를 감싼다", Instruction: "오류에 맥락을 붙인다.",
		Signals: []string{reviewKey(1, "c1"), reviewKey(2, "c2")}}
	f.runner.reply = script(draftReply(t, errorsRule, other), func(prompt string) string {
		if lensOf(prompt) == domain.LadoRuleLensCheckable {
			return verdictsReply(t, critiqueVerdict{Key: "wrap-errors", Verdict: domain.LadoRuleVerdictRefute, Reason: "거절된 규칙과 같다"})
		}
		return holdAll(t, "wrap-errors")(prompt)
	})

	run := runOnce(t, f, domain.LadoRuleRunManual)

	assertRefused(t, f, run, "use-internal-errors", domain.LadoRuleRefusedDuplicateKey, 4)
	for _, call := range []int{1, 4} {
		prompt := f.runner.prompt(call)
		for _, want := range []string{"use-internal-errors", "오류 패키지 규칙", "린트가 이미 잡는다", "DATA REJECTED"} {
			if !strings.Contains(prompt, want) {
				t.Fatalf("prompt of call %d lacks %q:\n%s", call, want, prompt)
			}
		}
	}
	if strings.Contains(f.runner.prompt(2), "DATA REJECTED") {
		t.Fatal("the prevents lens read the rejected proposals")
	}
}

func TestRunKeepsGoingOnDuplicateKey(t *testing.T) {
	f := newFixture(t)
	repeatedComments(f)
	other := domain.LadoRuleCandidate{Key: "wrap-errors", Name: "오류를 감싼다", Instruction: "오류에 맥락을 붙인다.",
		Signals: []string{reviewKey(1, "c1"), reviewKey(2, "c2")}}
	// Another writer takes the first key between the check and the insert.
	f.store.insertErr = func(p domain.LadoRuleProposal) error {
		if p.Key == "use-internal-errors" {
			return fmt.Errorf("%w: %s", domain.ErrLadoRuleProposalDuplicateKey, p.Key)
		}
		return nil
	}
	f.runner.reply = script(draftReply(t, errorsRule, other), holdAll(t, "use-internal-errors", "wrap-errors"))

	run := runOnce(t, f, domain.LadoRuleRunManual)

	if run.State != domain.LadoRuleRunDone || run.Proposed != 1 || run.Calls != 4 {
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
	if retry.State != domain.LadoRuleRunDone || retry.Proposed != 1 || f.runner.calls() != 4 {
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
