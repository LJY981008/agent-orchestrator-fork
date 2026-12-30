package ladoqueue

import (
	"strings"
	"testing"
)

// #191: every worker that reports done (single run, part, merge, integration
// and resolve) hears how to attach a question that does not block the work,
// once, and its --needs-input lines stay as they were.
func TestEveryDoneWorkerPromptNamesTheQuestionFlag(t *testing.T) {
	needsInput := map[string]string{
		"single":      "run `ao report --needs-input --note \"gh is unavailable here and <branch> is pushed: can you open the pull request from it?\nRecommendation: none\"`",
		"part":        needsInputLine,
		"merge":       "- If resolving needs a decision the plan does not make, run `ao report --needs-input --note \"<one-sentence question>?\"` with the choices and a `Recommendation:` line on the lines below, and wait.\n",
		"integration": "run `ao report --needs-input --note \"<one-sentence question>?\"` that names the contradiction, with the choices and a `Recommendation:` line on the lines below, and wait for the developer.",
		"resolve":     "- If resolving needs a decision the plan does not make, run `ao report --needs-input --note \"<the decision>\"` and wait.\n",
	}
	for role, prompt := range sharedFilesPrompts(sharedFilesInput()) {
		if n := strings.Count(prompt, wantDoneQuestions); n != 1 {
			t.Errorf("%s prompt has the --question guidance %d times, want once:\n%s", role, n, prompt)
		}
		if !strings.Contains(prompt, needsInput[role]) {
			t.Errorf("%s prompt lost its --needs-input line %q", role, needsInput[role])
		}
	}
	// In a task list, the guidance follows the done line as its own bullet.
	prompts := sharedFilesPrompts(sharedFilesInput())
	for _, role := range []string{"part", "merge", "resolve"} {
		done := strings.Index(prompts[role], "run `ao report --done --note")
		at := strings.Index(prompts[role], "- "+wantDoneQuestions+"\n")
		if done < 0 || at < done {
			t.Errorf("%s prompt: the --question bullet must follow the done line", role)
		}
	}
}
