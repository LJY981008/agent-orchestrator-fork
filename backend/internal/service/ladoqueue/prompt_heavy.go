package ladoqueue

// The paragraph on builds and tests that every LADO execution worker's prompt
// carries (#257, docs/LJY-PRD/TDD.md §5.3): run only the tests that cover the
// change while working, the full build and every test_commands entry once
// before the pull request, the CPU cap LADO puts on the worker's processes,
// and the `ao lado heavy` form that takes a turn for a heavy run across the
// computer. The limits come from ladotask.RunInput, which the dispatcher
// resolves from the dispatch settings on this computer's cores, so the
// prompt functions keep their signatures.

import (
	"fmt"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// heavyParagraph is the prompt's section on builds and tests for a worker of
// role. The CPU cap sentence goes without a cap (WorkerCPULimit 0), and the
// turn form goes while the turns are off (HeavyMaxRuns 0); what to run when
// stays in every prompt.
func heavyParagraph(in ladotask.RunInput, role sharedRole) string {
	var b strings.Builder
	b.WriteString("\n## Builds and tests on a shared computer\n\n")
	b.WriteString("Several LADO workers run on this computer at once, and their builds and tests share its CPU.\n\n")
	b.WriteString("- While you work, run only the tests that cover what you changed: one package, one test class, the files you touched. Do not run a full build or the full test suite after every edit.\n")
	b.WriteString("- " + fullRunLine(role) + "\n")
	b.WriteString("- Never skip a command of the plan's `test_commands`, narrow it or split it to save time: run each one as written. " +
		"Do not copy the repository to run builds or tests side by side.\n")
	if in.WorkerCPULimit > 0 {
		fmt.Fprintf(&b, "- LADO caps your session's processes, the builds and tests you start included, at %d CPU cores together. "+
			"Raising a tool's parallelism (Gradle `maxParallelForks` or an `-I` init script, `go test -p`, more test workers) does not make it faster: "+
			"leave the repository's build settings and the tools' defaults as they are. "+
			"Tests run slower under the cap: when one fails only by its own time limit, run it once more on its own and say so in your report instead of changing the test.\n",
			in.WorkerCPULimit)
	}
	if in.HeavyMaxRuns > 0 {
		b.WriteString(heavyTurnText(in.HeavyMaxRuns))
	}
	return b.String()
}

// fullRunLine says who runs the full build and every test_commands entry,
// and when: the worker itself before it opens or pushes to the pull request,
// or the integration worker on the merged result for the workers of a part.
func fullRunLine(role sharedRole) string {
	switch role {
	case rolePart:
		return "The full build and every command of the plan's `test_commands` run once on the merged result, before the pull request is opened: the integration worker runs them. Run the build and the tests that cover your part."
	case roleMerge:
		return "The full build and every command of the plan's `test_commands` run once on the merged result, before the pull request is opened: the integration worker runs them. Run the build and the tests that cover the conflicting files."
	case roleResolve:
		return "Run the full build and every command of the plan's `test_commands` once on the merged result before you push to the pull request."
	case roleIntegration:
		return "Run the full build and every command of the plan's `test_commands` once on the merged result before you open the pull request, and again only for what a later fix touches."
	}
	return "Run the full build and every command of the plan's `test_commands` once on the whole change before you open the pull request, and again only for what a later fix touches."
}

// heavyTurnText tells the worker to start each heavy run through
// `ao lado heavy --`, which waits for one of the computer's maxRuns turns:
// wrapping only the heavy command, a shell for several in one turn, a time
// limit inside the turn, and in the background, since the wait can outlast a
// foreground command. The hook refuses other forms (cli, #257).
func heavyTurnText(maxRuns int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "- Heavy runs take turns across this computer: at most %d run at once, for the workers of every task. "+
		"A heavy run is a full build, a full test run, container or integration tests that no filter such as `--tests` narrows, "+
		"and a command of the plan's `test_commands` unless it is a narrow run of one package or test or one light tool such as `tsc`. "+
		"Container or integration tests narrowed by a filter, as in `./gradlew containerTest --tests X`, are not heavy runs. "+
		"A `package.json` script is judged by the commands it actually runs, not by its name or by the plan's `test_commands`: "+
		"`npm run typecheck` that runs only `tsc` is light, and `npm run package` that packages the whole app is heavy. "+
		"Start each one through `ao lado heavy -- <command>`: it waits for a turn, runs the command with its input, output and exit code unchanged, and gives the turn back when the command ends. "+
		"Narrow runs need no turn.\n", maxRuns)
	b.WriteString("  - Wrap only the heavy command: `cd app && ao lado heavy -- ./gradlew build`, not `ao lado heavy -- cd app && ./gradlew build`.\n")
	b.WriteString("  - To run several commands in one turn, wrap a shell: `ao lado heavy -- sh -c 'cd app && ./gradlew build'`.\n")
	b.WriteString("  - Put a time limit inside the turn: `ao lado heavy -- timeout 600 ./gradlew test`, never `timeout 600` before `ao lado heavy`, which would count the wait.\n")
	b.WriteString("  - In Claude Code, run it in the background with `run_in_background: true` and `timeout: 7200000`: the wait can be longer than a foreground command may take. " +
		"While it waits it prints its place in line and what runs ahead of it. LADO does not take the wait for a stall, and moves your deadline by it.\n")
	b.WriteString("  - The command hook refuses a heavy command that is not wrapped this way and names the form to use.\n")
	return b.String()
}
