package domain

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func ruleReview(pr, comment string, task LadoTaskID, file string) LadoRuleEvidence {
	return LadoRuleEvidence{Kind: LadoRuleEvidenceReviewComment, SignalKey: LadoRuleReviewSignalKey(pr, comment),
		TaskID: task, PRURL: pr, File: file, Line: 3, Excerpt: "missing context"}
}

func ruleFailure(pr string, task LadoTaskID, kind LadoVerifyKind, name string) LadoRuleEvidence {
	return LadoRuleEvidence{Kind: LadoRuleEvidenceVerifyFailure, SignalKey: LadoRuleVerifySignalKey(pr, kind, name),
		TaskID: task, PRURL: pr, VerifyKind: kind, VerifyName: name, Excerpt: "exit 1"}
}

func TestValidateLadoRuleCandidate(t *testing.T) {
	const (
		prA  = "https://github.com/o/r/pull/1"
		prA2 = "https://github.com/o/r-front/pull/7"
		prB  = "https://github.com/o/r/pull/2"
	)
	work := []LadoRuleEvidence{
		ruleReview(prA, "c1", "task-a", "a.go"),
		ruleReview(prA, "c2", "task-a", "b.go"),
		ruleReview(prA2, "c3", "task-a", "c.ts"),
		ruleReview(prB, "c4", "task-b", "a.go"),
		ruleReview(prB, "c5", "task-b", ""),
		ruleFailure(prA, "task-a", LadoVerifyCommands, "npm test"),
		ruleFailure(prB, "task-b", LadoVerifyCommands, "npm test"),
		ruleFailure(prB, "task-b", LadoVerifyCommands, "go vet"),
	}
	key := func(e LadoRuleEvidence) string { return e.SignalKey }
	cases := []struct {
		name    string
		signals []string
		reason  string
		cited   int
	}{
		{"two tasks of inline comments", []string{key(work[0]), key(work[3])}, "", 2},
		{"duplicates are cited once", []string{key(work[0]), key(work[0]), " " + key(work[3])}, "", 2},
		{"one PR's comments", []string{key(work[0]), key(work[1])}, LadoRuleRefusedTooFewTasks, 0},
		{"the two PRs of one task", []string{key(work[0]), key(work[2])}, LadoRuleRefusedTooFewTasks, 0},
		{"a comment and an unrelated failure", []string{key(work[0]), key(work[7])}, LadoRuleRefusedTooFewTasks, 0},
		{"a comment and the same name failure do not add up", []string{key(work[0]), key(work[6])}, LadoRuleRefusedTooFewTasks, 0},
		{"a comment without a file does not count", []string{key(work[0]), key(work[4])}, LadoRuleRefusedTooFewTasks, 0},
		{"failures of one name in two tasks", []string{key(work[5]), key(work[6])}, "", 2},
		{"failures of two names", []string{key(work[5]), key(work[7])}, LadoRuleRefusedTooFewTasks, 0},
		{"a repeating group with other evidence", []string{key(work[5]), key(work[6]), key(work[1])}, "", 3},
		{"an unknown signal", []string{key(work[0]), "review:https://x#y"}, LadoRuleRefusedUnknownSignal, 0},
		{"no signal", nil, LadoRuleRefusedNoSignals, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := LadoRuleCandidate{Key: "Check Errors!", Name: " Wrap errors ", Instruction: "Wrap every error.",
				Signals: tc.signals, RelatedRules: []LadoRuleID{"a", " a ", ""}}
			got, evidence, err := ValidateLadoRuleCandidate(c, work)
			if reason := LadoRuleCandidateRefusal(err); reason != tc.reason {
				t.Fatalf("refusal = %q (err %v), want %q", reason, err, tc.reason)
			}
			if tc.reason != "" {
				if !errors.Is(err, ErrLadoRuleProposalInvalid) {
					t.Fatalf("err = %v, want ErrLadoRuleProposalInvalid", err)
				}
				return
			}
			if len(evidence) != tc.cited || len(got.Signals) != tc.cited {
				t.Fatalf("cited %d evidence and %d signals, want %d", len(evidence), len(got.Signals), tc.cited)
			}
			if got.Key != "check-errors" || got.Name != "Wrap errors" {
				t.Errorf("normalized key %q name %q", got.Key, got.Name)
			}
			if len(got.RelatedRules) != 1 || got.RelatedRules[0] != "a" {
				t.Errorf("related rules = %v, want [a]", got.RelatedRules)
			}
		})
	}
}

func TestValidateLadoRuleCandidateTexts(t *testing.T) {
	work := []LadoRuleEvidence{
		ruleReview("https://h/o/r/pull/1", "c1", "t1", "a.go"),
		ruleReview("https://h/o/r/pull/2", "c2", "t2", "a.go"),
	}
	base := LadoRuleCandidate{Key: "k", Name: "n", Instruction: "i",
		Signals: []string{work[0].SignalKey, work[1].SignalKey}}
	for name, edit := range map[string]func(*LadoRuleCandidate){
		"an empty key":         func(c *LadoRuleCandidate) { c.Key = "!!" },
		"an empty name":        func(c *LadoRuleCandidate) { c.Name = " " },
		"a long name":          func(c *LadoRuleCandidate) { c.Name = strings.Repeat("가", LadoRuleProposalNameMax+1) },
		"a long category":      func(c *LadoRuleCandidate) { c.Category = strings.Repeat("x", LadoRuleProposalCategoryMax+1) },
		"an empty instruction": func(c *LadoRuleCandidate) { c.Instruction = "" },
		"a long instruction":   func(c *LadoRuleCandidate) { c.Instruction = strings.Repeat("x", LadoRuleProposalInstructionMax+1) },
	} {
		c := base
		edit(&c)
		if _, _, err := ValidateLadoRuleCandidate(c, work); LadoRuleCandidateRefusal(err) != LadoRuleRefusedInvalidText {
			t.Errorf("%s: err = %v, want %s", name, err, LadoRuleRefusedInvalidText)
		}
	}
	if _, _, err := ValidateLadoRuleCandidate(base, work); err != nil {
		t.Fatalf("base candidate refused: %v", err)
	}
}

func TestLadoRuleSignalsRepeat(t *testing.T) {
	a := ruleReview("https://h/o/r/pull/1", "c1", "t1", "a.go")
	b := ruleReview("https://h/o/r/pull/2", "c2", "t1", "a.go")
	c := ruleReview("https://h/o/r/pull/3", "c3", "t2", "a.go")
	f := ruleFailure("https://h/o/r/pull/3", "t2", LadoVerifyRequiredChecks, "build")
	switch {
	case LadoRuleSignalsRepeat([]LadoRuleEvidence{a, b}):
		t.Error("two PRs of one task repeat")
	case LadoRuleSignalsRepeat([]LadoRuleEvidence{a, f}):
		t.Error("a comment and a failure repeat")
	case !LadoRuleSignalsRepeat([]LadoRuleEvidence{a, b, c}):
		t.Error("comments of two tasks do not repeat")
	}
}

func TestNormalizeLadoRuleProposalKey(t *testing.T) {
	for in, want := range map[string]string{
		"Wrap Errors":             "wrap-errors",
		"  --wrap__errors--  ":    "wrap-errors",
		"테스트 must-pass":           "must-pass",
		"":                        "",
		"!!!":                     "",
		strings.Repeat("ab-", 40): strings.TrimRight(strings.Repeat("ab-", 40)[:LadoRuleProposalKeyMax], "-"),
	} {
		if got := NormalizeLadoRuleProposalKey(in); got != want {
			t.Errorf("NormalizeLadoRuleProposalKey(%q) = %q, want %q", in, got, want)
		}
		if got := NormalizeLadoRuleProposalKey(in); len(got) > LadoRuleProposalKeyMax {
			t.Errorf("key %q is longer than %d", got, LadoRuleProposalKeyMax)
		}
	}
}

func TestLadoRuleSignalKeysAndHash(t *testing.T) {
	if got := LadoRuleReviewSignalKey("https://h/o/r/pull/1", "PRRC_kw"); got != "review:https://h/o/r/pull/1#PRRC_kw" {
		t.Errorf("review key = %q", got)
	}
	if got := LadoRuleVerifySignalKey("https://h/o/r/pull/1", LadoVerifyCommands, "npm test"); got != "verify:https://h/o/r/pull/1:commands:npm test" {
		t.Errorf("verify key = %q", got)
	}
	if got := LadoRuleRetireKey("lado-rule-x", 3); got != "retire:lado-rule-x:v3" {
		t.Errorf("retire key = %q", got)
	}
	if got := LadoRuleProposalRuleID("p1"); got != "lado-rule-from-p1" {
		t.Errorf("rule id = %q", got)
	}
	one := LadoRuleSignalsSHA256([]string{"b", "a", "a"})
	if one != LadoRuleSignalsSHA256([]string{"a", "b"}) || len(one) != 64 {
		t.Errorf("hash depends on order or duplicates: %s", one)
	}
	if one == LadoRuleSignalsSHA256([]string{"a"}) {
		t.Error("different sets hash the same")
	}
	if LadoRuleSignalsSHA256(nil) == "" {
		t.Error("the empty set has no hash")
	}
}

func TestLadoRuleProposalSettings(t *testing.T) {
	def := DefaultLadoRuleProposalSettings()
	if def.Enabled || def.IntervalHours != 168 || def.WindowDays != 60 || def.MaxCandidates != 3 ||
		def.MaxInputKiB != 48 || def.MaxRunsPerDay != 5 || def.RetireAfterDays != 120 || def.EnabledAt != nil {
		t.Fatalf("defaults = %+v", def)
	}
	if err := def.Validate(); err != nil {
		t.Fatalf("defaults invalid: %v", err)
	}
	var partial LadoRuleProposalSettings
	if err := json.Unmarshal([]byte(`{"enabled":true,"windowDays":30}`), &partial); err != nil {
		t.Fatal(err)
	}
	want := def
	want.Enabled, want.WindowDays = true, 30
	if partial.Enabled != want.Enabled || partial.WindowDays != want.WindowDays || partial.IntervalHours != want.IntervalHours ||
		partial.RetireAfterDays != want.RetireAfterDays {
		t.Fatalf("partial = %+v, want %+v", partial, want)
	}
	for name, edit := range map[string]func(*LadoRuleProposalSettings){
		"interval low":    func(s *LadoRuleProposalSettings) { s.IntervalHours = 23 },
		"interval high":   func(s *LadoRuleProposalSettings) { s.IntervalHours = 721 },
		"window low":      func(s *LadoRuleProposalSettings) { s.WindowDays = 6 },
		"window high":     func(s *LadoRuleProposalSettings) { s.WindowDays = 181 },
		"candidates zero": func(s *LadoRuleProposalSettings) { s.MaxCandidates = 0 },
		"candidates high": func(s *LadoRuleProposalSettings) { s.MaxCandidates = 11 },
		"input low":       func(s *LadoRuleProposalSettings) { s.MaxInputKiB = 7 },
		"input high":      func(s *LadoRuleProposalSettings) { s.MaxInputKiB = 129 },
		"runs zero":       func(s *LadoRuleProposalSettings) { s.MaxRunsPerDay = 0 },
		"runs high":       func(s *LadoRuleProposalSettings) { s.MaxRunsPerDay = 51 },
		"retire low":      func(s *LadoRuleProposalSettings) { s.RetireAfterDays = 29 },
		"retire high":     func(s *LadoRuleProposalSettings) { s.RetireAfterDays = 366 },
	} {
		s := def
		edit(&s)
		if err := s.Validate(); !errors.Is(err, ErrLadoRuleProposalSettingsInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	var explicit LadoRuleProposalSettings
	if err := json.Unmarshal([]byte(`{"maxCandidates":0}`), &explicit); err != nil {
		t.Fatal(err)
	}
	if err := explicit.Validate(); !errors.Is(err, ErrLadoRuleProposalSettingsInvalid) {
		t.Errorf("an explicit 0 was taken for the default: %v", err)
	}
	if err := json.Unmarshal([]byte(`{"maxCandidates":"x"}`), &explicit); !errors.Is(err, ErrLadoRuleProposalSettingsInvalid) {
		t.Errorf("bad JSON: err = %v", err)
	}
}

func TestLadoRuleProposalValidate(t *testing.T) {
	add := LadoRuleProposal{ID: "p", ProjectID: "proj", Kind: LadoRuleProposalAdd, State: LadoRuleProposalPending,
		Key: "k", Scope: LadoScopeProject, ScopeID: "proj", Name: "n", Instruction: "i", Enforcement: LadoEnforcementPrompt}
	retire := LadoRuleProposal{ID: "r", Kind: LadoRuleProposalRetire, State: LadoRuleProposalPending,
		Key: LadoRuleRetireKey("x", 2), Scope: LadoScopeGlobal, Name: "x", Enforcement: LadoEnforcementPrompt,
		TargetRuleID: "x", TargetVersion: 2}
	for name, p := range map[string]LadoRuleProposal{"add": add, "retire": retire} {
		if err := p.Validate(); err != nil {
			t.Errorf("%s refused: %v", name, err)
		}
	}
	for name, edit := range map[string]func(*LadoRuleProposal){
		"unknown kind":          func(p *LadoRuleProposal) { p.Kind = "edit" },
		"unknown state":         func(p *LadoRuleProposal) { p.State = "open" },
		"empty key":             func(p *LadoRuleProposal) { p.Key = "" },
		"validator enforcement": func(p *LadoRuleProposal) { p.Enforcement = LadoEnforcementValidator },
		"task scope":            func(p *LadoRuleProposal) { p.Scope = LadoScopeTask },
		"project scope no id":   func(p *LadoRuleProposal) { p.ScopeID = "" },
		"global scope with id":  func(p *LadoRuleProposal) { p.Scope = LadoScopeGlobal },
		"add without project":   func(p *LadoRuleProposal) { p.ProjectID = "" },
		"add without text":      func(p *LadoRuleProposal) { p.Instruction = " " },
		"long instruction":      func(p *LadoRuleProposal) { p.Instruction = strings.Repeat("x", 2001) },
	} {
		p := add
		edit(&p)
		if err := p.Validate(); !errors.Is(err, ErrLadoRuleProposalInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	r := retire
	r.TargetVersion = 0
	if err := r.Validate(); !errors.Is(err, ErrLadoRuleProposalInvalid) {
		t.Errorf("retire without version: err = %v", err)
	}
	if err := (LadoRuleProposalApproval{Scope: LadoScopeTask}).Validate(); !errors.Is(err, ErrLadoRuleProposalInvalid) {
		t.Errorf("task scope approval: err = %v", err)
	}
	if err := (LadoRuleProposalApproval{}).Validate(); err != nil {
		t.Errorf("empty approval: %v", err)
	}
}

func TestClipLadoRuleText(t *testing.T) {
	if got := ClipLadoRuleText("  short ", 10); got != "short" {
		t.Errorf("short = %q", got)
	}
	long := strings.Repeat("가", 700)
	got := ClipLadoRuleText(long, LadoRuleEvidenceExcerptMax)
	if n := len([]rune(got)); n != LadoRuleEvidenceExcerptMax || !strings.HasSuffix(got, "…") {
		t.Errorf("clipped to %d runes: %q…", n, got[:10])
	}
}

func TestLadoRuleProposalErrorCarriesOriginStack(t *testing.T) {
	s := DefaultLadoRuleProposalSettings()
	s.WindowDays = 0
	errorstest.RequireOriginStack(t, s.Validate(), "domain")
	_, _, err := ValidateLadoRuleCandidate(LadoRuleCandidate{Key: "k", Name: "n", Instruction: "i"}, nil)
	errorstest.RequireOriginStack(t, err, "domain")
	for _, sentinel := range []error{ErrLadoRuleProposalNotFound, ErrLadoRuleProposalDecided, ErrLadoRuleProposalStale,
		ErrLadoRuleProposalInvalid, ErrLadoRuleProposalLimit, ErrLadoRuleProposalSettingsInvalid, ErrLadoRuleProposalDuplicateKey} {
		errorstest.RequireStackless(t, sentinel)
	}
}
