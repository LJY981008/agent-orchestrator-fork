package ladoqueue

import (
	"strings"
	"testing"
)

// wantAskForm is the question form section (#192), written out so a change to
// it shows in the tests.
const wantAskForm = "## Questions for the developer\n\n" +
	"An `ao report --needs-input` note is a question the developer answers in LADO's Ask list, which shows its first line as the title. " +
	"Write the note in this form; LADO refuses a note whose first line breaks it, and says why:\n\n" +
	"- First line: one question in one sentence, at most 140 characters, ending in `?`. " +
	"When the question asks to allow something risky, such as writing to a production database, sending data outside or anything that cannot be undone, start the line with `[risk]`.\n" +
	"- Then, each on its own line: `Options:` the choices and what happens with each; `Recommendation:` the choice you recommend and why; `If no answer:` what happens while nobody answers.\n" +
	"- Last, `Background:` the evidence and details, which the Ask list folds away.\n" +
	"- Keep the whole note within 1000 characters.\n\n" +
	"For example: `ao report --needs-input --note \"Should the cache key include the locale?\n" +
	"Options: yes (one entry per locale) / no (one shared entry)\n" +
	"Recommendation: yes, the pages differ by locale.\n" +
	"If no answer: the work waits.\n" +
	"Background: <what you found>\"`\n\n" +
	"A tool, permission or precondition error is not a question for the developer: report it with `ao report --stuck`. " +
	"For `ao report --needs-input` reports, this section comes before any other instruction about them.\n"

func TestAskFormParagraphIsTheWrittenForm(t *testing.T) {
	if got := askFormParagraph(); got != wantAskForm {
		t.Fatalf("askFormParagraph() =\n%s\nwant\n%s", got, wantAskForm)
	}
	if askFormMaxFirstLine != 140 || askFormMaxNote != 1000 {
		t.Fatalf("limits = %d, %d; want 140 and 1000", askFormMaxFirstLine, askFormMaxNote)
	}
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
// lines ask for a one-sentence question, with the choices below it.
func TestDecisionPlaceholdersAreQuestions(t *testing.T) {
	prompts := sharedFilesPrompts(sharedFilesInput())
	for role, line := range map[string]string{
		"part":        "- If you cannot go on without a decision, run `ao report --needs-input --note \"<one-sentence question ending in ?>\"` with the choices on the lines below, and wait.\n",
		"merge":       "- If resolving needs a decision the plan does not make, run `ao report --needs-input --note \"<one-sentence question ending in ?>\"` with the choices on the lines below, and wait.\n",
		"integration": "run `ao report --needs-input --note \"<one-sentence question ending in ?>\"` that names the contradiction, with the choices on the lines below, and wait for the developer.",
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
