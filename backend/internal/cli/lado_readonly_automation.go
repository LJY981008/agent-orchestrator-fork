package cli

// LADO fork (#135): the hook decision of a read-only automation session of a
// project in LADO mode. The session manager marks such a session with
// domain.LadoPlanWorkerEnv and domain.LadoReadOnlyAutomationEnv, so the hook
// takes the plan worker's path and answerLadoPlanWorker gives it this
// decision. It is a whitelist, like a plan worker's: reading tools, the
// read-only git and gh commands, Write, Edit and MultiEdit only inside the
// session's artifact folder (domain.LadoAutomationArtifactDirEnv), and the ao
// artifact add and ao report commands. A call the whitelist refuses is
// checked once more against the automation's extra allowances
// (lado_automation_allowance.go), which the developer confirmed in the
// desktop app.

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// ladoReadOnlyAutomationTools are the tools a read-only automation uses
// without a check: they read, or keep its own to-do list.
var ladoReadOnlyAutomationTools = []string{"Read", "Grep", "Glob", "LS", "TodoWrite"}

// ladoReadOnlyAutomationWriteTools write one file, named by file_path; they
// pass only inside the artifact folder, never through an extra allowance.
var ladoReadOnlyAutomationWriteTools = []string{"Write", "Edit", "MultiEdit"}

// ladoReadOnlyAutomationFixedRules is the fixed part of a refused call's
// message.
const ladoReadOnlyAutomationFixedRules = "LADO read-only automation: this session may not change the repository and nobody can approve a prompt. " +
	"Allowed: Read, Grep, Glob, LS and TodoWrite; git log, show, diff, status, ls-files and ls-tree; gh issue view, gh pr view and gh pr diff, " +
	"optionally piped into head, tail, wc or grep; Write, Edit and MultiEdit with an absolute file_path inside the artifact folder; " +
	"ao artifact add with paths inside the artifact folder; and ao report. " +
	"Redirections such as 2>&1, command lists, substitutions and globs are refused, and so is everything else, " +
	"commits, pushes and pull requests included."

// ladoReadOnlyAutomationSession reports whether the hook runs for a read-only
// automation session.
func ladoReadOnlyAutomationSession() bool {
	return os.Getenv(domain.LadoReadOnlyAutomationEnv) == "1"
}

// ladoReadOnlyAutomationCall is the part of a hook payload the decision reads.
type ladoReadOnlyAutomationCall struct {
	ToolName  string `json:"tool_name"`
	ToolInput struct {
		Command  string `json:"command"`
		FilePath string `json:"file_path"`
	} `json:"tool_input"`
}

// ladoReadOnlyAutomationToolDecision decides one tool call of a read-only
// automation session: the fixed whitelist first, then the extra allowances
// the session started with. It reports whether to allow it.
func ladoReadOnlyAutomationToolDecision(payload []byte) bool {
	var call ladoReadOnlyAutomationCall
	if json.Unmarshal(payload, &call) != nil {
		return false
	}
	if ladoReadOnlyAutomationFixedDecision(call) {
		return true
	}
	return ladoAutomationAllowanceDecision(call, ladoAutomationAllowances())
}

// ladoReadOnlyAutomationFixedDecision is the fixed whitelist.
func ladoReadOnlyAutomationFixedDecision(call ladoReadOnlyAutomationCall) bool {
	switch {
	case slices.Contains(ladoReadOnlyAutomationTools, call.ToolName):
		return true
	case slices.Contains(ladoReadOnlyAutomationWriteTools, call.ToolName):
		return ladoAutomationArtifactPath(call.ToolInput.FilePath)
	case call.ToolName == "Bash":
		return ladoReadOnlyAutomationCommand(call.ToolInput.Command)
	}
	return false
}

// ladoReadOnlyAutomationCommand reports whether a Bash command is one of the
// fixed read-only commands: one pipeline of a read-only git or gh command
// and filters, ao artifact add with paths inside the artifact folder, or ao
// report.
func ladoReadOnlyAutomationCommand(command string) bool {
	segments, ok := shellPipeline(strings.TrimSuffix(strings.TrimSpace(command), "\n"))
	if !ok || len(segments) == 0 {
		return false
	}
	first := segments[0]
	if len(segments) == 1 && len(first) >= 2 && first[0] == "ao" {
		switch {
		case first[1] == "report":
			return true
		case len(first) >= 3 && first[1] == "artifact" && first[2] == "add":
			return ladoAutomationArtifactAdd(first[3:])
		}
		return false
	}
	return ladoPlanReadCommand(first) && ladoAutomationFilters(segments[1:])
}

// ladoAutomationFilters reports whether every command after the first in a
// pipeline is a filter: head, tail, wc or grep.
func ladoAutomationFilters(segments [][]string) bool {
	for _, filter := range segments {
		if len(filter) == 0 || !slices.Contains(ladoPlanFilters, filter[0]) {
			return false
		}
	}
	return true
}

// ladoAutomationArtifactAdd reports whether the arguments of ao artifact add
// name only paths inside the artifact folder, absolute or relative to it,
// with --json the one option.
func ladoAutomationArtifactAdd(args []string) bool {
	dir := os.Getenv(domain.LadoAutomationArtifactDirEnv)
	paths := 0
	for _, arg := range args {
		if arg == "--json" {
			continue
		}
		if strings.HasPrefix(arg, "-") || dir == "" {
			return false
		}
		if !filepath.IsAbs(arg) {
			// ao artifact add reads a relative path from the artifact folder.
			arg = filepath.Join(dir, arg)
		}
		if !ladoAutomationArtifactPath(arg) {
			return false
		}
		paths++
	}
	return paths > 0
}

// ladoAutomationArtifactPath reports whether path is a file inside the
// session's artifact folder: absolute, inside the folder once cleaned, and
// inside it as well once the symbolic links of the folder and of the path's
// nearest existing parent are resolved. An empty or relative folder admits
// nothing.
func ladoAutomationArtifactPath(path string) bool {
	dir := os.Getenv(domain.LadoAutomationArtifactDirEnv)
	if dir == "" || path == "" || !filepath.IsAbs(dir) || !filepath.IsAbs(path) {
		return false
	}
	dir, path = filepath.Clean(dir), filepath.Clean(path)
	if !ladoPathInside(dir, path) {
		return false
	}
	realDir, ok := ladoResolveExisting(dir)
	if !ok {
		return false
	}
	realPath, ok := ladoResolveExisting(path)
	return ok && ladoPathInside(realDir, realPath)
}

// ladoPathInside reports whether path is strictly below dir; both are clean
// and absolute. filepath.Rel compares as the platform does.
func ladoPathInside(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	if err != nil || rel == "." || filepath.IsAbs(rel) {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// ladoResolveExisting resolves the symbolic links of path's nearest existing
// ancestor, path itself included, and joins the rest back on. A link that
// exists but cannot be resolved, such as a dangling one a write would follow,
// and any error but "does not exist" report false.
func ladoResolveExisting(path string) (string, bool) {
	var rest []string
	for current := path; ; {
		if _, err := os.Lstat(current); err == nil {
			resolved, err := filepath.EvalSymlinks(current)
			if err != nil {
				return "", false
			}
			slices.Reverse(rest)
			return filepath.Join(append([]string{resolved}, rest...)...), true
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", false
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", false
		}
		rest = append(rest, filepath.Base(current))
		current = parent
	}
}

// ladoReadOnlyAutomationDenyMessage is what a refused read-only automation
// reads: the fixed rules, its artifact folder and its extra allowances.
func ladoReadOnlyAutomationDenyMessage() string {
	var b strings.Builder
	b.WriteString(ladoReadOnlyAutomationFixedRules)
	if dir := os.Getenv(domain.LadoAutomationArtifactDirEnv); dir != "" {
		b.WriteString(" Artifact folder: " + dir + ".")
	} else {
		b.WriteString(" This session has no artifact folder, so it writes no files.")
	}
	b.WriteString(ladoAutomationAllowancesDescription(ladoAutomationAllowances()))
	return b.String()
}
