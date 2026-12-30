package ladoqueue

import (
	"regexp"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// wantAskForm is the question form section (#192), written out so a change to
// it shows in the tests.
const wantAskForm = "## Questions for the developer\n\n" +
	"An `ao report --needs-input` note is a question the developer answers in LADO's Ask list, which shows its first line as the title. " +
	"Write the note in this form; LADO refuses a note whose first line breaks it or that has no `Recommendation:` line above `Background:`, and says why:\n\n" +
	"- First line: one question in one sentence, at most 140 characters, ending in `?`. " +
	"When the question asks to allow something risky, such as writing to a production database, sending data outside or anything that cannot be undone, start the line with `[risk]`.\n" +
	"- Then, each on its own line: `Options:` the choices and what happens with each; " +
	"`Recommendation:` the choice you recommend and why, in one line that makes sense as the answer when the developer takes it with one press and it is sent back to you as written, " +
	"or `Recommendation: none` when you recommend none; `If no answer:` what happens while nobody answers.\n" +
	"- Last, `Background:` the evidence and details, which the Ask list folds away.\n" +
	"- Keep the whole note within 1000 characters.\n\n" +
	"For example: `ao report --needs-input --note \"Should the cache key include the locale?\n" +
	"Options: yes (one entry per locale) / no (one shared entry)\n" +
	"Recommendation: include the locale, the pages differ by locale.\n" +
	"If no answer: the work waits.\n" +
	"Background: <what you found>\"`\n\n" +
	"A tool, permission or precondition error is not a question for the developer: report it with `ao report --stuck`. " +
	"For `ao report --needs-input` reports, this section comes before any other instruction about them.\n"

func TestAskFormParagraphIsTheWrittenForm(t *testing.T) {
	if got := askFormParagraph(); got != wantAskForm {
		t.Fatalf("askFormParagraph() =\n%s\nwant\n%s", got, wantAskForm)
	}
	// The section reads its limits, mark and stuck sentence from the domain
	// package, whose check refuses a note that breaks them.
	if domain.LadoAskQuestionMaxFirstLine != 140 || domain.MaxReportTextCharacters != 1000 {
		t.Fatalf("limits = %d, %d; want 140 and 1000", domain.LadoAskQuestionMaxFirstLine, domain.MaxReportTextCharacters)
	}
	if domain.LadoAskRiskMark != "[risk]" {
		t.Fatalf("risk mark = %q", domain.LadoAskRiskMark)
	}
	if !strings.Contains(wantAskForm, domain.LadoAskStuckSentence+" ") {
		t.Fatalf("the section lacks the stuck sentence %q", domain.LadoAskStuckSentence)
	}
}

// needsInputNote is a --needs-input note a prompt writes out, up to its
// closing quote; needsInputFirstLine is the first line a prompt names for one.
var (
	needsInputNote      = regexp.MustCompile(`ao report --needs-input --note "([^"]*)"`)
	needsInputFirstLine = regexp.MustCompile("ao report --needs-input` with the note's first line `([^`]*)`")
)

// #192 (contract C): every needs-input note a LADO worker's prompt shows, the
// placeholders included, has a first line domain.CheckLadoAskQuestion takes,
// so a worker that follows its instructions is not refused. The resolve
// worker's reserved-number note is checked too: it stays a question.
func TestNeedsInputNoteExamplesPassTheQuestionCheck(t *testing.T) {
	prompts := sharedFilesPrompts(sharedFilesInput())
	prompts["gitlab single"] = workerPrompt(gitlabTask(t), mrRunInput(mrPlanText), "main", false, nil, verifySkills{})
	parts := []contractTestPart{{id: "api", title: "Items API", steps: []int{1}}, {id: "ui", title: "Items view", steps: []int{2}}}
	plan := contractTestPlan([]string{"Serve GET /items.", "Show the items."}, parts, "# Items\n\n## 계약\n\nGET /items returns `[]Item`.\n")
	run := contractTestRun(parts)
	prompts["contract part"] = contractTestPrompt(plan, partByID(run, "api"), run)

	seen := map[string]bool{}
	for role, prompt := range prompts {
		type shown struct{ note, after string }
		var notes []shown
		for _, re := range []*regexp.Regexp{needsInputNote, needsInputFirstLine} {
			for _, m := range re.FindAllStringSubmatchIndex(prompt, -1) {
				notes = append(notes, shown{prompt[m[2]:m[3]], sentenceAfter(prompt[m[1]:])})
			}
		}
		if len(notes) == 0 {
			t.Errorf("%s prompt shows no needs-input note", role)
		}
		for _, n := range notes {
			note := n.note
			if role == "resolve" && note == "<the decision>" {
				// A resolve worker is no Ask worker (domain.IsLadoAskWorkerClientRequestID):
				// its decision goes to needs_human unchecked, so the plan keeps it.
				continue
			}
			first := domain.LadoAskQuestionFirstLine(note)
			seen[first] = true
			if err := domain.CheckLadoAskQuestion(note); err != nil {
				t.Errorf("%s prompt: note %q: %v", role, first, err)
			}
			// #280: a note written out in full carries its recommendation line;
			// one shown only in part asks for the line in the words after it.
			if err := domain.CheckLadoAskRecommendation(note); err != nil && !strings.Contains(n.after, "`Recommendation:") {
				t.Errorf("%s prompt: note %q has no Recommendation: line and the words after it ask for none (%q): %v", role, first, n.after, err)
			}
		}
	}
	for _, want := range []string{
		askDecisionNote,
		"Should the cache key include the locale?",
		"gh is unavailable here and <branch> is pushed: can you open the pull request from it?",
		"The push printed no merge request URL: can you open the merge request for <branch>?",
		"LADO reserved <number> for <track> but the base has <its largest number>: which number should <track> use?",
	} {
		if !seen[want] {
			t.Errorf("no prompt shows the note %q; saw %v", want, seen)
		}
	}
}

func sentenceAfter(rest string) string {
	if end := strings.IndexAny(rest, ".\n"); end >= 0 {
		return rest[:end]
	}
	return rest
}

// #192: the workers whose questions reach the Ask list (single run, part,
// merge and integration) hear the question form once; the resolve worker,
// whose question is no Ask, does not.
func TestAskWorkerPromptsCarryTheQuestionForm(t *testing.T) {
	for role, prompt := range sharedFilesPrompts(sharedFilesInput()) {
		want := 1
		if role == "resolve" {
			want = 0
		}
		if n := strings.Count(prompt, wantAskForm); n != want {
			t.Errorf("%s prompt has the question form %d times, want %d:\n%s", role, n, want, prompt)
		}
	}
}

// #192: the decision questions of the part, merge, integration and contract
// lines ask for a one-sentence question, with the choices and a
// Recommendation: line below it (#280).
func TestDecisionPlaceholdersAreQuestions(t *testing.T) {
	prompts := sharedFilesPrompts(sharedFilesInput())
	for role, line := range map[string]string{
		"part":        "- If you cannot go on without a decision, run `ao report --needs-input --note \"<one-sentence question>?\"` with the choices and a `Recommendation:` line on the lines below, and wait.\n",
		"merge":       "- If resolving needs a decision the plan does not make, run `ao report --needs-input --note \"<one-sentence question>?\"` with the choices and a `Recommendation:` line on the lines below, and wait.\n",
		"integration": "run `ao report --needs-input --note \"<one-sentence question>?\"` that names the contradiction, with the choices and a `Recommendation:` line on the lines below, and wait for the developer.",
	} {
		if !strings.Contains(prompts[role], line) {
			t.Errorf("%s prompt lacks %q", role, line)
		}
	}
	for _, old := range []string{"<what you need>", "<the contradiction and the choices>", "<the change and why>"} {
		for role, prompt := range prompts {
			if strings.Contains(prompt, old) {
				t.Errorf("%s prompt keeps the old placeholder %q", role, old)
			}
		}
	}
}
