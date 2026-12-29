package ladoqueue

import (
	"strings"
	"testing"
)

// #257: every execution worker hears to run only the tests that cover its
// change while it works, the full run of every test_commands entry once
// before the pull request, the CPU cap and the turn form, by role.
func TestLadoHeavyParagraphInEveryWorkerPrompt(t *testing.T) {
	in := mrRunInput(mrPlanText)
	in.HeavyMaxRuns, in.WorkerCPULimit = 2, 4
	fullRun := map[string]string{
		"single":      "Run the full build and every command of the plan's `test_commands` once on the whole change before you open the pull request",
		"integration": "Run the full build and every command of the plan's `test_commands` once on the merged result before you open the pull request",
		"part":        "The full build and every command of the plan's `test_commands` run once on the merged result, before the pull request is opened: the integration worker runs them. Run the build and the tests that cover your part.",
		"merge":       "The full build and every command of the plan's `test_commands` run once on the merged result, before the pull request is opened: the integration worker runs them. Run the build and the tests that cover the conflicting files.",
		"resolve":     "Run the full build and every command of the plan's `test_commands` once on the merged result before you push to the pull request.",
	}
	prompts := sharedFilesPrompts(in)
	if len(prompts) != len(fullRun) {
		t.Fatalf("prompts %d, want %d", len(prompts), len(fullRun))
	}
	for role, prompt := range prompts {
		wantAll(t, role, prompt, []string{
			"\n## Builds and tests on a shared computer\n\n",
			"- While you work, run only the tests that cover what you changed",
			fullRun[role],
			"- Never skip a command of the plan's `test_commands`, narrow it or split it to save time: run each one as written.",
			"at 4 CPU cores together",
			"leave the repository's build settings and the tools' defaults as they are",
			"Heavy runs take turns across this computer: at most 2 run at once",
			"container or integration tests that no filter such as `--tests` narrows",
			"Container or integration tests narrowed by a filter, as in `./gradlew containerTest --tests X`, are not heavy runs.",
			"unless it is a narrow run of one package or test or one light tool such as `tsc`",
			"A `package.json` script is judged by the commands it actually runs, not by its name or by the plan's `test_commands`",
			"Start each one through `ao lado heavy -- <command>`",
			"`cd app && ao lado heavy -- ./gradlew build`, not `ao lado heavy -- cd app && ./gradlew build`",
			"`ao lado heavy -- sh -c 'cd app && ./gradlew build'`",
			"`ao lado heavy -- timeout 600 ./gradlew test`",
			"`run_in_background: true` and `timeout: 7200000`",
			"LADO does not take the wait for a stall, and moves your deadline by it.",
		}, nil)
		// The section stays after the plan, so a plan cannot push it out of
		// the prompt's end the shared files close.
		if strings.Index(prompt, "## Builds and tests on a shared computer") < strings.Index(prompt, "## Approved plan") {
			t.Errorf("%s: the builds and tests section comes before the plan", role)
		}
	}
	for role, other := range fullRun {
		for otherRole, prompt := range prompts {
			if otherRole != role && strings.Contains(prompt, other) {
				t.Errorf("%s prompt holds the %s full run line", otherRole, role)
			}
		}
	}
}

// With the turns and the cap off, the prompts leave out the turn form and the
// cap, and still say what to run when.
func TestLadoHeavyParagraphOff(t *testing.T) {
	in := mrRunInput(mrPlanText)
	for role, prompt := range sharedFilesPrompts(in) {
		wantAll(t, role, prompt, []string{
			"## Builds and tests on a shared computer",
			"- While you work, run only the tests that cover what you changed",
			"every command of the plan's `test_commands`",
			"- Never skip a command of the plan's `test_commands`",
		}, nil)
		for _, gone := range []string{"ao lado heavy", "Heavy runs take turns", "CPU cores together", "run_in_background"} {
			if strings.Contains(prompt, gone) {
				t.Errorf("%s: with the turns and the cap off the prompt holds %q", role, gone)
			}
		}
	}

	// Each half goes on its own.
	in.WorkerCPULimit = 3
	for role, prompt := range sharedFilesPrompts(in) {
		if !strings.Contains(prompt, "at 3 CPU cores together") || strings.Contains(prompt, "ao lado heavy") {
			t.Errorf("%s: with the cap only, the prompt should name the cap and no turn", role)
		}
	}
	in.WorkerCPULimit, in.HeavyMaxRuns = 0, 1
	for role, prompt := range sharedFilesPrompts(in) {
		if strings.Contains(prompt, "CPU cores together") || !strings.Contains(prompt, "at most 1 run at once") {
			t.Errorf("%s: with the turns only, the prompt should name the turns and no cap", role)
		}
	}
}
