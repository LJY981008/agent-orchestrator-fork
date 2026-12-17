package cli

// LADO fork (#170): the hook decision of a LADO self-watch analyst. An
// analyst is a read-only session like a plan worker, marked with both
// domain.LadoPlanWorkerEnv and domain.LadoSelfAnalystEnv: it reads the code
// with Read, Grep, Glob and git's read commands, and hands LADO one report
// through the report command in the exact grammar of
// domain.LadoSelfReportCommandMatches. It files no issue, writes no
// knowledge note and submits no plan: LADO does what the report asks.

import (
	"encoding/json"
	"os"
	"slices"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// ladoSelfAnalystDenyMessage is what a refused analyst reads.
var ladoSelfAnalystDenyMessage = "LADO self-watch analyst: you are read-only and nobody can approve a prompt. " +
	"Allowed: Read, Grep, Glob, LS and TodoWrite; git log, show, diff, status, ls-files and ls-tree, " +
	"optionally piped into head, tail, wc or grep; and the report command, as one command in exactly this form " +
	"(a here-document with a single-quoted delimiter that comes once, as the last line):\n  " +
	domain.LadoSelfReportCommandUsage() + "\n" +
	"Redirections such as 2>&1, command lists, substitutions and globs are refused, and so is everything else: " +
	"gh commands, ao lado plan submit and ao lado knowledge included. LADO files the issue from your report."

// ladoSelfAnalystMarkConflictMessage is what a session marked as an analyst
// and as another LADO read-only role reads: its launch environment is wrong,
// so the hook allows nothing rather than guess which role widens it.
const ladoSelfAnalystMarkConflictMessage = "LADO self-watch analyst: this session is marked as an analyst and as another LADO read-only role. " +
	"LADO refuses every tool call of such a session; stop and let LADO start the analysis again."

// ladoSelfAnalystTools are the tools an analyst uses without a check: they
// read, or keep its own to-do list.
var ladoSelfAnalystTools = []string{"Read", "Grep", "Glob", "LS", "TodoWrite"}

// ladoSelfAnalystSession reports whether the hook runs for a self-watch
// analyst.
func ladoSelfAnalystSession() bool {
	return os.Getenv(domain.LadoSelfAnalystEnv) == "1"
}

// ladoSelfAnalystMarkConflict reports whether the analyst's mark comes with
// a judge's, a gardener's or a read-only automation's. The session manager
// never launches such a session; the hook refuses it whole, so no other mark
// widens an analyst and the analyst's mark widens no other role.
func ladoSelfAnalystMarkConflict() bool {
	return ladoSelfAnalystSession() && (ladoJudgeSession() || ladoGardenerSession() || ladoReadOnlyAutomationSession())
}

// ladoSelfAnalystToolDecision decides one tool call of an analyst. It
// reports whether to allow it.
func ladoSelfAnalystToolDecision(payload []byte) bool {
	var p struct {
		ToolName  string `json:"tool_name"`
		ToolInput struct {
			Command string `json:"command"`
		} `json:"tool_input"`
	}
	if json.Unmarshal(payload, &p) != nil {
		return false
	}
	if slices.Contains(ladoSelfAnalystTools, p.ToolName) {
		return true
	}
	return p.ToolName == "Bash" && ladoSelfAnalystCommand(p.ToolInput.Command)
}

// ladoSelfAnalystCommand reports whether a Bash command is one an analyst
// may run: the report command in domain's grammar, or a read-only git
// command optionally piped into a filter.
func ladoSelfAnalystCommand(command string) bool {
	// A carriage return is refused before trimming: the shell would not end
	// a here-document at "EOF\r".
	if strings.ContainsRune(command, '\r') {
		return false
	}
	command = strings.TrimSpace(command)
	if _, ok := domain.LadoSelfReportCommandMatches(command); ok {
		return true
	}
	segments, ok := shellPipeline(command)
	if !ok || len(segments) == 0 {
		return false
	}
	if len(segments[0]) == 0 || segments[0][0] != "git" || !ladoPlanReadCommand(segments[0]) {
		return false
	}
	for _, filter := range segments[1:] {
		if len(filter) == 0 || !slices.Contains(ladoPlanFilters, filter[0]) {
			return false
		}
	}
	return true
}
