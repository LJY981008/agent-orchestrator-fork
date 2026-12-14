package cli

// LADO fork: the guard of a worker automation session (issue #164). A project
// in LADO mode may run an automation with the permissions of a LADO execution
// worker: shell, database and browser tools without an allowance list. Such a
// session still changes no code outside a LADO task: AO's Claude Code
// PreToolUse and PermissionRequest hooks refuse every git push, opening or
// merging a pull request or merge request, gh api and glab api calls that
// are not GET (and every GraphQL call), the ao commands other than reporting
// and showing output, and the AO MCP tools other than reporting, rendering
// and reading. A call the guard allows gets no output: the session's own
// permission flow then goes on as before.
//
// Like the push guard (lado_push_guard.go) it reads the command string. A push
// inside a script file, a call to the daemon's API with curl, a database
// write and a file written outside the workspace are not seen; the standing
// instructions and the desktop app's confirmation say so.

import (
	"encoding/json"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// ladoWorkerAutomationSession reports whether the hook runs for a worker
// automation session.
func ladoWorkerAutomationSession() bool {
	return os.Getenv(domain.LadoWorkerAutomationEnv) == "1"
}

// answerLadoWorkerAutomationGuard answers a worker automation session's
// PreToolUse or PermissionRequest hook when its call exports code or moves
// another session. It writes nothing for any other call. It reports whether
// the hook is done: a permission prompt it refused reports no activity, since
// nothing waits.
func answerLadoWorkerAutomationGuard(out io.Writer, event string, payload []byte) (bool, error) {
	if event != "pre-tool-use" && event != "permission-request" {
		return false, nil
	}
	reason := ladoWorkerAutomationDecision(payload)
	if reason == "" {
		return false, nil
	}
	if event == "pre-tool-use" {
		var res claudePreToolUseHookOutput
		res.HookSpecificOutput.HookEventName = "PreToolUse"
		res.HookSpecificOutput.PermissionDecision = "deny"
		res.HookSpecificOutput.PermissionDecisionReason = reason
		return false, json.NewEncoder(out).Encode(res)
	}
	var res claudePermissionHookOutput
	res.HookSpecificOutput.HookEventName = "PermissionRequest"
	res.HookSpecificOutput.Decision.Behavior = "deny"
	res.HookSpecificOutput.Decision.Message = reason
	return true, json.NewEncoder(out).Encode(res)
}

// ladoAOToolPrefix starts AO's MCP tools.
const ladoAOToolPrefix = "mcp__ao__"

// ladoWorkerAutomationDecision reads a hook payload and returns why its call
// is refused, or "" to let it through.
func ladoWorkerAutomationDecision(payload []byte) string {
	var p struct {
		ToolName  string `json:"tool_name"`
		ToolInput struct {
			Command string `json:"command"`
		} `json:"tool_input"`
	}
	if json.Unmarshal(normalizeHookPayload(payload), &p) != nil {
		return ""
	}
	why := ""
	switch {
	case strings.HasPrefix(p.ToolName, ladoAOToolPrefix):
		if !slices.Contains(domain.LadoWorkerAutomationAOTools, p.ToolName) {
			why = "the AO tool " + p.ToolName + " can start, message or change sessions, pull requests or automations"
		}
	case slices.Contains(ladoPushGuardTools, p.ToolName):
		why = ladoWorkerAutomationCheck(p.ToolInput.Command, 0)
	}
	if why == "" {
		return ""
	}
	return ladoWorkerAutomationReason(why)
}

// ladoWorkerAutomationReason is what a refused session reads: why, and what
// to do instead.
func ladoWorkerAutomationReason(why string) string {
	return "LADO worker automation: " + why + ". 이 자동화는 코드를 내보내거나 다른 세션을 움직이지 않는다. " +
		"바꿀 것은 LADO 작업으로 남기고, ao report 로 알린다 " +
		"(This automation exports no code and moves no other session; leave changes to a LADO task and say so with ao report)."
}

// ladoWorkerAutomationCheck returns why command is refused, or "".
func ladoWorkerAutomationCheck(command string, depth int) string {
	if depth > ladoMaxCommandDepth {
		if ladoWorkerAutomationMentions(command) {
			return "the command nests too deep to read safely and mentions a push, a merge, an API call or ao; write it as one plain command"
		}
		return ""
	}
	parsed, ok := ladoShellSplit(command)
	if !ok {
		if ladoWorkerAutomationMentions(command) {
			return "the command could not be read safely (an unfinished quote or substitution) and mentions a push, a merge, an API call or ao; write it as one plain command"
		}
		return ""
	}
	for _, words := range parsed.commands {
		words = ladoStripCommandPrefix(words)
		if len(words) == 0 {
			continue
		}
		args := words[1:]
		why := ""
		switch ladoProgram(words[0]) {
		case "git":
			why = ladoWorkerAutomationGit(args)
		case "gh":
			why = ladoWorkerAutomationHub(args, "gh", "pr")
		case "glab":
			why = ladoWorkerAutomationHub(args, "glab", "mr")
		case "ao":
			why = ladoWorkerAutomationAO(args)
		case "bash", "sh", "zsh", "dash", "ksh":
			if script, ok := ladoShellScriptArg(args); ok {
				why = ladoWorkerAutomationCheck(script, depth+1)
			}
		case "eval":
			why = ladoWorkerAutomationCheck(strings.Join(args, " "), depth+1)
		}
		if why != "" {
			return why
		}
	}
	for _, nested := range parsed.nested {
		if why := ladoWorkerAutomationCheck(nested, depth+1); why != "" {
			return why
		}
	}
	return ""
}

// ladoAOWord finds ao as a word of a command the guard cannot read.
var ladoAOWord = regexp.MustCompile(`(^|[^A-Za-z0-9_.-])ao([^A-Za-z0-9_.-]|$)`)

// ladoWorkerAutomationMentions reports whether a command the guard cannot
// read may do what it refuses.
func ladoWorkerAutomationMentions(command string) bool {
	lower := strings.ToLower(command)
	return ladoMentionsPushOrMerge(command) ||
		strings.Contains(lower, "api") && (strings.Contains(lower, "gh") || strings.Contains(lower, "glab")) ||
		strings.Contains(lower, "pr create") || strings.Contains(lower, "mr create") ||
		ladoAOWord.MatchString(lower)
}

// ladoWorkerAutomationGit refuses every git push, past git's own options. A
// -c option that defines an alias running push is refused too.
func ladoWorkerAutomationGit(args []string) string {
	i := 0
loop:
	for i < len(args) {
		a := args[i]
		switch {
		case a == "-c" && i+1 < len(args):
			key, value, _ := strings.Cut(args[i+1], "=")
			if strings.HasPrefix(strings.ToLower(key), "alias.") && strings.Contains(strings.ToLower(value), "push") {
				return "git -c alias runs git push, which sends commits to a remote"
			}
			i += 2
		case slices.Contains([]string{"-C", "--git-dir", "--work-tree", "--namespace", "--config-env", "--super-prefix", "--list-cmds"}, a):
			i += 2
		case strings.HasPrefix(a, "-"):
			i++
		default:
			break loop
		}
	}
	if i < len(args) && args[i] == "push" {
		return "git push sends commits to a remote"
	}
	return ""
}

// ladoHubRepoOptions are the gh and glab options whose value is the next
// word, before the command.
var ladoHubRepoOptions = []string{"-R", "--repo"}

// ladoWorkerAutomationHub refuses gh pr create and merge (glab mr create and
// merge) and the api calls that are not GET.
func ladoWorkerAutomationHub(args []string, program, group string) string {
	for _, verb := range []string{"create", "merge"} {
		if ladoSubcommand(args, ladoHubRepoOptions, group, verb) {
			return program + " " + group + " " + verb + " opens or merges a pull request or merge request"
		}
	}
	if len(args) > 0 && args[0] == "api" {
		return ladoWorkerAutomationAPI(args[1:], program)
	}
	return ""
}

// ladoAPIValueOptions are gh api's and glab api's options whose value is the
// next word.
var ladoAPIValueOptions = []string{
	"-X", "--method", "-f", "-F", "--field", "--raw-field", "--input", "-H", "--header",
	"-q", "--jq", "-t", "--template", "--hostname", "--cache", "-p", "--preview",
}

// ladoAPIFieldOptions send a request body, which makes gh api and glab api
// POST unless a method is named.
var ladoAPIFieldOptions = []string{"-f", "-F", "--field", "--raw-field", "--input"}

// ladoWorkerAutomationAPI refuses a gh api or glab api call that is not GET:
// a method other than GET, or without a method a field or an input, which
// make it POST. Every GraphQL call is refused, as a mutation is a POST to the
// same endpoint as a query.
func ladoWorkerAutomationAPI(args []string, program string) string {
	method, fields, endpoint := "", false, ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, value, inline := strings.Cut(a, "=")
		switch {
		case a == "--":
			if endpoint == "" && i+1 < len(args) {
				endpoint = args[i+1]
			}
			i = len(args)
		case name == "-X" || name == "--method":
			if !inline && i+1 < len(args) {
				value = args[i+1]
				i++
			}
			method = value
		case strings.HasPrefix(a, "-X") && len(a) > 2:
			method = a[2:]
		case slices.Contains(ladoAPIFieldOptions, name):
			fields = true
			if !inline {
				i++
			}
		case (strings.HasPrefix(a, "-f") || strings.HasPrefix(a, "-F")) && len(a) > 2 && !strings.HasPrefix(a, "--"):
			fields = true
		case slices.Contains(ladoAPIValueOptions, name):
			if !inline {
				i++
			}
		case strings.HasPrefix(a, "-"):
		default:
			if endpoint == "" {
				endpoint = a
			}
		}
	}
	path := strings.ToLower(strings.TrimRight(endpoint, "/"))
	if path == "graphql" || strings.HasSuffix(path, "/graphql") {
		return program + " api graphql can change the repository with a mutation"
	}
	if method != "" && !strings.EqualFold(method, "GET") {
		return program + " api with method " + method + " can change the repository"
	}
	if method == "" && fields {
		return program + " api with a field or an input sends a POST that can change the repository"
	}
	return ""
}

// ladoWorkerAutomationAO refuses the ao commands outside
// domain.LadoWorkerAutomationAOCommands: starting, messaging or claiming
// sessions and PRs, merging, and changing automations or LADO.
func ladoWorkerAutomationAO(args []string) string {
	for _, a := range args {
		if a == "--" {
			continue
		}
		if strings.HasPrefix(a, "-") {
			continue
		}
		if slices.Contains(domain.LadoWorkerAutomationAOCommands, a) {
			return ""
		}
		return "ao " + a + " can start, message or change sessions, pull requests, automations or LADO"
	}
	return ""
}
