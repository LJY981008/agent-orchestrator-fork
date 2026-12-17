package cli

// LADO fork (#122): the hook decision of a LADO completion judge. A judge is
// a read-only session like a plan worker, marked with both
// domain.LadoPlanWorkerEnv and domain.LadoCompletionJudgeEnv: it reads the
// code with Read, Grep, Glob and the plan worker's read commands, and sends
// only its verdict, through `ao lado completion submit` in the exact grammar
// of domain.LadoCompletionSubmitMatches. It never submits a plan, writes a
// knowledge note or reports.

import (
	"encoding/json"
	"os"
	"slices"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// ladoJudgeDenyMessage is what a refused judge reads.
var ladoJudgeDenyMessage = "LADO completion judge: you are read-only and nobody can approve a prompt. " +
	"Allowed: Read, Grep, Glob, LS and TodoWrite; git log, show, diff, status, ls-files and ls-tree; gh issue view, gh pr view and gh pr diff, " +
	"optionally piped into head, tail, wc or grep; and your verdict, once, as one command in exactly this form " +
	"(a here-document with a single-quoted delimiter that comes once, as the last line):\n  " +
	domain.LadoCompletionSubmitUsage() + "\n" +
	"Redirections such as 2>&1, command lists, substitutions and globs are refused, and so is everything else: " +
	"editing or writing files, commits, pushes, pull requests, ao report, ao lado plan submit and ao lado knowledge."

// ladoJudgeMarkConflictMessage is what a session marked as a judge and as
// another read-only role reads: its launch environment is wrong, so the hook
// allows nothing rather than guess which role widens it.
const ladoJudgeMarkConflictMessage = "LADO completion judge: this session is marked as a judge and as another LADO read-only role. " +
	"LADO refuses every tool call of such a session; stop and let LADO start the judge again."

// ladoJudgeTools are the tools a judge uses without a check: they read, or
// keep its own to-do list.
var ladoJudgeTools = []string{"Read", "Grep", "Glob", "LS", "TodoWrite"}

// ladoJudgeSession reports whether the hook runs for a completion judge.
func ladoJudgeSession() bool {
	return os.Getenv(domain.LadoCompletionJudgeEnv) == "1"
}

// ladoJudgeMarkConflict reports whether the judge's mark comes with a
// gardener's or a read-only automation's: no LADO session is both.
func ladoJudgeMarkConflict() bool {
	return ladoJudgeSession() && (ladoGardenerSession() || ladoReadOnlyAutomationSession())
}

// ladoJudgeToolDecision decides one tool call of a judge. It reports whether
// to allow it.
func ladoJudgeToolDecision(payload []byte) bool {
	var p struct {
		ToolName  string `json:"tool_name"`
		ToolInput struct {
			Command string `json:"command"`
		} `json:"tool_input"`
	}
	if json.Unmarshal(payload, &p) != nil {
		return false
	}
	if slices.Contains(ladoJudgeTools, p.ToolName) {
		return true
	}
	return p.ToolName == "Bash" && ladoJudgeCommand(p.ToolInput.Command)
}

// ladoJudgeCommand reports whether a Bash command is one a judge may run:
// the submit command in domain's grammar, or a read-only git or gh command
// optionally piped into a filter.
func ladoJudgeCommand(command string) bool {
	// A carriage return is refused before trimming: the shell would not end
	// a here-document at "EOF\r".
	if strings.ContainsRune(command, '\r') {
		return false
	}
	command = strings.TrimSpace(command)
	if _, ok := domain.LadoCompletionSubmitMatches(command); ok {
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
