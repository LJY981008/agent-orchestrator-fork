package ladotask

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// sizingDraft is a draft plan of the given number of steps, split into the
// given parts, each written as "id:first-last" over one path of its own,
// with "@dep,dep" after it for the parts it depends on.
func sizingDraft(steps int, parts ...string) []byte {
	var b strings.Builder
	b.WriteString("---\ntask: lado-task-1\nissue: github:acme/demo#1\nbase_ref: main\nsteps:\n")
	for i := 1; i <= steps; i++ {
		fmt.Fprintf(&b, "  - Step %d\n", i)
	}
	b.WriteString("acceptance_criteria:\n  - It works\naffected_paths:\n  - backend/**\n" +
		"test_commands: []\nrisk: low\npermission_ceiling: auto\nreview:\n  required: true\nplan_source: issue\n")
	if len(parts) > 0 {
		b.WriteString("parts:\n")
	}
	for _, part := range parts {
		part, deps, _ := strings.Cut(part, "@")
		id, span, _ := strings.Cut(part, ":")
		from, to, _ := strings.Cut(span, "-")
		first, _ := strconv.Atoi(from)
		last, _ := strconv.Atoi(to)
		numbers := []string{}
		for n := first; n <= last; n++ {
			numbers = append(numbers, fmt.Sprint(n))
		}
		fmt.Fprintf(&b, "  - id: %s\n    title: The %s part\n    steps: [%s]\n    affected_paths:\n      - backend/%s/**\n    depends_on: [%s]\n",
			id, id, strings.Join(numbers, ", "), id, strings.ReplaceAll(deps, ",", ", "))
	}
	b.WriteString("---\n\nPlan.\n")
	return []byte(b.String())
}

// The critic hears the sizing limits in every review and is told to report
// them as major findings.
func TestCriticPromptStatesThePartSizingLimits(t *testing.T) {
	prompt := criticPrompt(domain.LadoPlanRequest{ID: "req-1"}, sizingDraft(10, "store:1-2", "api:3-4", "ui:5-6", "docs:7-8@store,api"))
	for _, want := range []string{
		"## Part sizing", "at most 7 steps", "about 5 files", "2 to 3 steps in one package or one area",
		"more than 4 steps or more than 8 affected_paths", "more than 200 files", "git -C <repository folder> ls-files",
		"more than 10000 files", "major finding", "compacts again and again", "costs more than the work",
		"a small plan split into parts", "a part of too many steps", "paths or files are too wide", "several one-step parts",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("critic prompt lacks %q:\n%s", want, prompt)
		}
	}
	if sizing, draft := strings.Index(prompt, "## Part sizing"), strings.Index(prompt, "## Draft"); sizing > draft {
		t.Fatalf("the sizing section comes after the draft:\n%s", prompt)
	}
	if strings.Contains(prompt, "size warnings:") {
		t.Fatalf("a draft within the limits lists warnings:\n%s", prompt)
	}
}

// A small plan split into parts is named in the critic's sizing section.
func TestCriticPromptListsASmallSplitPlan(t *testing.T) {
	prompt := criticPrompt(domain.LadoPlanRequest{ID: "req-1"}, sizingDraft(3, "backend:1-2", "frontend:3-3"))
	section := prompt[strings.Index(prompt, "## Part sizing"):strings.Index(prompt, "## Draft")]
	for _, want := range []string{"size warnings:", domain.LadoPlanWarningSmallSplit + ": the plan has 3 steps, at most 7, and names 2 parts"} {
		if !strings.Contains(section, want) {
			t.Fatalf("sizing section lacks %q:\n%s", want, section)
		}
	}
}

// A part of too many steps is named, with its count and the limit.
func TestCriticPromptListsAPartOfManySteps(t *testing.T) {
	prompt := criticPrompt(domain.LadoPlanRequest{ID: "req-1"}, sizingDraft(8, "core:1-6", "ui:7-8"))
	section := prompt[strings.Index(prompt, "## Part sizing"):strings.Index(prompt, "## Draft")]
	want := "part core: " + domain.LadoPlanPartWarningSteps + ", 6 over the limit of 4"
	if !strings.Contains(section, want) {
		t.Fatalf("sizing section lacks %q:\n%s", want, section)
	}
	if strings.Contains(section, "part ui:") || strings.Contains(section, domain.LadoPlanWarningSmallSplit) {
		t.Fatalf("sizing section warns of more than the core part:\n%s", section)
	}
}

// The critic hears the split rules of #127: at least 4 parts in at most 2
// phases, contracts first, and a reasoned unsplit plan is acceptable.
func TestCriticPromptStatesTheSplitRules(t *testing.T) {
	prompt := criticPrompt(domain.LadoPlanRequest{ID: "req-1"}, sizingDraft(10, "store:1-2", "api:3-4", "ui:5-6", "docs:7-8@store,api"))
	section := prompt[strings.Index(prompt, "## Part sizing"):strings.Index(prompt, "## Draft")]
	for _, want := range []string{
		"the number of phases, not the number of parts, sets the time", "about 1.07 times faster than one worker",
		"a split names at least 4 parts that run in at most 2 phases", "`## 계약`", "fake or stub",
		"depends_on is only for a part whose code cannot build or run without an earlier part's code",
		domain.LadoPlanWarningUnsplit + " is acceptable, and not a major finding, when the prose says in one line why the work cannot be split into at least 4 parts in at most 2 phases",
	} {
		if !strings.Contains(section, want) {
			t.Fatalf("sizing section lacks %q:\n%s", want, section)
		}
	}
	major := section[strings.Index(section, "Report each of these as a major finding"):]
	for _, want := range []string{
		"- " + domain.LadoPlanWarningFewParts + ", a split into fewer than 4 parts: suggest one worker instead",
		"Accept it only when the plan says why",
		"- " + domain.LadoPlanWarningChain + ", parts chained into more than 2 phases with a small part among them",
		"names another part in depends_on although it only needs a contract from it",
		"without the contract between them written in the plan's `## 계약` section",
	} {
		if !strings.Contains(major, want) {
			t.Fatalf("major list lacks %q:\n%s", want, major)
		}
	}
}

// A split into three parts is named as a few-parts split.
func TestCriticPromptListsAFewPartsSplit(t *testing.T) {
	prompt := criticPrompt(domain.LadoPlanRequest{ID: "req-1"}, sizingDraft(9, "a:1-3", "b:4-6", "c:7-9"))
	section := prompt[strings.Index(prompt, "## Part sizing"):strings.Index(prompt, "## Draft")]
	want := domain.LadoPlanWarningFewParts + ": the plan names 3 parts, fewer than 4"
	if !strings.Contains(section, want) {
		t.Fatalf("sizing section lacks %q:\n%s", want, section)
	}
	if strings.Contains(section, "- "+domain.LadoPlanWarningChain+":") || strings.Contains(section, "- "+domain.LadoPlanWarningSmallSplit+":") {
		t.Fatalf("sizing section warns of more than a few-parts split:\n%s", section)
	}
}

// A chain of small parts in three phases is named, with its first small part.
func TestCriticPromptListsAChainedSplit(t *testing.T) {
	prompt := criticPrompt(domain.LadoPlanRequest{ID: "req-1"}, sizingDraft(10, "store:1-2", "service:3-4@store", "ui:5-6@service", "docs:7-8"))
	section := prompt[strings.Index(prompt, "## Part sizing"):strings.Index(prompt, "## Draft")]
	want := domain.LadoPlanWarningChain + ": the parts run in 3 phases, more than 2, and part store has at most 3 steps"
	if !strings.Contains(section, want) {
		t.Fatalf("sizing section lacks %q:\n%s", want, section)
	}
	if strings.Contains(section, "- "+domain.LadoPlanWarningFewParts+":") {
		t.Fatalf("a four-part chain is warned of as a few-parts split:\n%s", section)
	}
}
