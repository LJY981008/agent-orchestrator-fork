package cli

// LADO fork (#106): the hook decision of a LADO part reviewer. A part
// reviewer is a read-only session LADO starts when a part of a run reports
// done, before LADO merges the part. The session manager marks it with
// domain.LadoPlanWorkerEnv and domain.LadoPartReviewerEnv, so the hook takes
// the plan worker's path and answerLadoPlanWorker gives it this decision: the
// plan worker's reading tools and read-only git and gh commands, and its
// verdict in the exact form `ao lado part-review submit` takes. Everything
// else is refused, a knowledge note and a plan submission included.

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// ladoPartReviewerDenyMessage is what a refused part reviewer reads.
const ladoPartReviewerDenyMessage = "LADO part reviewer: you are read-only and nobody can approve a prompt. " +
	"Allowed: Read, Grep, Glob, LS and TodoWrite; git log, show, diff, status, ls-files and ls-tree (git -C <folder> for another repository); " +
	"gh issue view, gh pr view and gh pr diff, optionally piped into head, tail, wc or grep; and your verdict, as one command in exactly this form:\n" +
	"  ao lado part-review submit --request <review id> --verdict <approved|changes_requested> <<'LADO_REVIEW_EOF'\n" +
	"  <the findings>\n" +
	"  LADO_REVIEW_EOF\n" +
	"with the delimiter alone on the last line. Redirections such as 2>&1, command lists, substitutions and globs are refused, " +
	"and so is everything else: editing or writing files, commits, pushes, knowledge notes and ao lado plan submit included. " +
	"Report what the part must fix as findings; do not fix it."

// ladoPartReviewerTools are the tools a part reviewer uses without a check:
// they read, or keep its own to-do list.
var ladoPartReviewerTools = []string{"Read", "Grep", "Glob", "LS", "NotebookRead", "TodoWrite"}

// ladoPartReviewSubmitHead is the first line of a verdict: the command with
// the review id and the verdict, in this order, then a single-quoted
// here-document delimiter, so the findings are never expanded.
var ladoPartReviewSubmitHead = regexp.MustCompile(`^ao lado part-review submit --request [A-Za-z0-9_-]+ --verdict (?:approved|changes_requested) <<'([A-Za-z_][A-Za-z0-9_]*)'$`)

// ladoPartReviewerSession reports whether the hook runs for a part reviewer.
func ladoPartReviewerSession() bool {
	return os.Getenv(domain.LadoPartReviewerEnv) == "1"
}

// ladoPartReviewerToolDecision decides one tool call of a part reviewer. It
// reports whether to allow it.
func ladoPartReviewerToolDecision(payload []byte) bool {
	var p struct {
		ToolName  string `json:"tool_name"`
		ToolInput struct {
			Command string `json:"command"`
		} `json:"tool_input"`
	}
	if json.Unmarshal(payload, &p) != nil {
		return false
	}
	if slices.Contains(ladoPartReviewerTools, p.ToolName) {
		return true
	}
	return p.ToolName == "Bash" && ladoPartReviewerCommand(p.ToolInput.Command)
}

// ladoPartReviewerCommand reports whether a Bash command is one a part
// reviewer may run: its verdict in the form LADO gives, or a read-only git or
// gh command optionally piped into a filter.
func ladoPartReviewerCommand(command string) bool {
	// A carriage return is refused before trimming: the shell would not end
	// a here-document at "EOF\r".
	if strings.ContainsRune(command, '\r') {
		return false
	}
	command = strings.TrimSpace(command)
	if ladoQuotedHereDocument(command, ladoPartReviewSubmitHead) {
		return true
	}
	segments, ok := shellPipeline(command)
	if !ok || len(segments) == 0 || !ladoPlanReadCommand(segments[0]) {
		return false
	}
	for _, filter := range segments[1:] {
		if len(filter) == 0 || !slices.Contains(ladoPlanFilters, filter[0]) {
			return false
		}
	}
	return true
}
