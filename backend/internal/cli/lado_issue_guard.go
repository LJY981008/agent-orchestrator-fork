package cli

// LADO fork: the issue write guard of a LADO orchestrator (issue #134). LADO
// pins a task's issue with each plan revision; a comment or an edit of the
// issue after that marks the revision issue_edited and blocks its approval.
// AO's Claude Code PreToolUse and PermissionRequest hooks read each Bash
// command of a LADO orchestrator before it runs. When the command writes to
// an issue (a comment, or a new title or body), the hook asks the daemon
// whether that issue belongs to a LADO task with a plan revision or a pending
// plan request, and refuses the command when it does. The daemon decides; the
// hook only reads the command. A command that writes no issue never reaches
// the daemon.
//
// The guard stops mistakes, not intent: a write inside a script file, an
// alias, curl, gh api graphql or an MCP tool is not seen, and a daemon that
// does not answer lets the command through. The dispatch check of the pinned
// issue stays the last line.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ladoOrchestratorEnv marks the launch environment of a LADO orchestrator: a
// Claude Code orchestrator of a project in LADO mode. It has the value of
// domain.LadoOrchestratorEnv, which the launch side sets to "1".
const ladoOrchestratorEnv = "AO_LADO_ORCHESTRATOR"

// ladoOrchestratorSession reports whether the hook runs for a LADO
// orchestrator. A plan worker or an execution worker has its own guard, so a
// mark that leaks into one does not matter.
func ladoOrchestratorSession() bool {
	return os.Getenv(ladoOrchestratorEnv) == "1" && !ladoPlanWorkerSession() && !ladoExecutionWorkerSession()
}

// ladoIssueWriteCheckTimeout bounds the daemon's decision on one issue write.
const ladoIssueWriteCheckTimeout = 3 * time.Second

// Issue providers and actions, as the daemon's issue-write-checks API names
// them.
const (
	ladoIssueProviderGitHub = "github"
	ladoIssueProviderGitLab = "gitlab"
	ladoIssueActionComment  = "comment"
	ladoIssueActionEdit     = "edit"
)

// ladoIssueWrite is one write to an issue that a command makes.
type ladoIssueWrite struct {
	Provider string
	// Repo is owner/repo on GitHub, the project's full path on GitLab; ""
	// when the command does not say and the folder has no origin remote.
	Repo   string
	Number int
	Action string
}

// ladoIssueWriteCheckRequest mirrors the daemon's request body of
// POST /api/v1/lado/issue-write-checks.
type ladoIssueWriteCheckRequest struct {
	SessionID string `json:"sessionId"`
	Provider  string `json:"provider"`
	Repo      string `json:"repo,omitempty"`
	Number    int    `json:"number"`
	Action    string `json:"action"`
}

// ladoIssueWriteCheckResponse mirrors the daemon's answer.
type ladoIssueWriteCheckResponse struct {
	Blocked  bool   `json:"blocked"`
	TaskID   string `json:"taskId,omitempty"`
	Issue    string `json:"issue,omitempty"`
	Revision int    `json:"revision,omitempty"`
	Message  string `json:"message,omitempty"`
}

// answerLadoIssueGuard answers a LADO orchestrator's PreToolUse or
// PermissionRequest hook when its command writes to an issue the daemon
// protects. It writes nothing for any other call, and nothing when the daemon
// cannot decide: that failure goes to the hook failure log. It reports whether
// the hook is done: a permission prompt it refused reports no activity.
func (c *commandContext) answerLadoIssueGuard(ctx context.Context, agent, event, sessionID string, payload []byte) (bool, error) {
	if event != "pre-tool-use" && event != "permission-request" {
		return false, nil
	}
	writes, unreadable := ladoIssueGuardPayloadWrites(payload, execLadoGit{})
	if unreadable != "" {
		return ladoWriteHookDeny(c.deps.Out, event, "LADO orchestrator: "+unreadable+".")
	}
	for _, write := range writes {
		decision, err := c.checkLadoIssueWrite(ctx, sessionID, write)
		if err != nil {
			c.reportHookFailure(agent, event, sessionID, fmt.Errorf("lado issue write check: %w", err))
			continue
		}
		if decision.Blocked {
			return ladoWriteHookDeny(c.deps.Out, event, ladoIssueWriteDenyReason(write, decision))
		}
	}
	return false, nil
}

// checkLadoIssueWrite asks the daemon whether the session may make write.
func (c *commandContext) checkLadoIssueWrite(ctx context.Context, sessionID string, write ladoIssueWrite) (ladoIssueWriteCheckResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, ladoIssueWriteCheckTimeout)
	defer cancel()
	var res ladoIssueWriteCheckResponse
	err := c.postJSON(ctx, "lado/issue-write-checks", ladoIssueWriteCheckRequest{
		SessionID: sessionID,
		Provider:  write.Provider,
		Repo:      write.Repo,
		Number:    write.Number,
		Action:    write.Action,
	}, &res)
	return res, err
}

// ladoIssueWriteDenyReason is what a refused orchestrator reads: the daemon's
// message, or a plain one when the daemon gave none.
func ladoIssueWriteDenyReason(write ladoIssueWrite, decision ladoIssueWriteCheckResponse) string {
	if msg := strings.TrimSpace(decision.Message); msg != "" {
		return msg
	}
	issue := decision.Issue
	if issue == "" {
		issue = write.Repo + "#" + strconv.Itoa(write.Number)
	}
	task := decision.TaskID
	if task == "" {
		task = "{taskId}"
	}
	return "LADO orchestrator: " + issue + " belongs to a LADO task with a plan revision or a pending plan request. " +
		"A comment or an edit of the issue now marks the plan issue_edited and blocks its approval. " +
		"Ask for a plan change with POST /api/v1/lado/tasks/" + task + "/plan-requests and a note instead, " +
		"and keep decisions in the project memo or a LADO knowledge note."
}

// ladoWriteHookDeny writes a Claude Code deny answer for event with reason.
// It reports whether the hook is done, as answerLadoPushGuard does.
func ladoWriteHookDeny(out io.Writer, event, reason string) (bool, error) {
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

// ladoIssueGuardPayloadWrites reads a hook payload and returns the issue
// writes of its command, and why the command cannot be read when it may
// write an issue ("" otherwise).
func ladoIssueGuardPayloadWrites(payload []byte, git ladoGitReader) ([]ladoIssueWrite, string) {
	var p struct {
		ToolName  string `json:"tool_name"`
		Cwd       string `json:"cwd"`
		ToolInput struct {
			Command string `json:"command"`
		} `json:"tool_input"`
	}
	if json.Unmarshal(normalizeHookPayload(payload), &p) != nil || !slices.Contains(ladoPushGuardTools, p.ToolName) {
		return nil, ""
	}
	cwd := strings.TrimSpace(p.Cwd)
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	return newLadoIssueGuard(git).scan(p.ToolInput.Command, cwd)
}

// ladoIssueGuard reads one command. It reads git lazily, once per folder.
type ladoIssueGuard struct {
	git     ladoGitReader
	configs map[string]map[string][]string
	writes  []ladoIssueWrite
}

func newLadoIssueGuard(git ladoGitReader) *ladoIssueGuard {
	return &ladoIssueGuard{git: git, configs: map[string]map[string][]string{}}
}

// scan returns the issue writes command makes when run in cwd, and why it
// cannot be read when it may write an issue.
func (g *ladoIssueGuard) scan(command, cwd string) ([]ladoIssueWrite, string) {
	g.writes = nil
	why := g.check(command, cwd, 0)
	return g.writes, why
}

func (g *ladoIssueGuard) check(command, cwd string, depth int) string {
	if depth > ladoMaxCommandDepth {
		if ladoMentionsIssueWrite(command) {
			return "the command nests too deep to read safely and mentions a gh or glab issue write; write it as one plain command"
		}
		return ""
	}
	parsed, ok := ladoShellSplit(command)
	if !ok {
		if ladoMentionsIssueWrite(command) {
			return "the command could not be read safely (an unfinished quote or substitution) and mentions a gh or glab issue write; write it as one plain command"
		}
		return ""
	}
	dir := cwd
	for _, all := range parsed.commands {
		words := ladoStripCommandPrefix(all)
		if len(words) == 0 {
			continue
		}
		prefix := all[:len(all)-len(words)]
		args := words[1:]
		switch ladoProgram(words[0]) {
		case "cd", "pushd":
			if len(args) > 0 && args[0] != "-" && !strings.Contains(args[0], "$") && !strings.HasPrefix(args[0], "~") {
				dir = ladoJoinDir(dir, args[0])
			}
		case "gh":
			g.checkGH(args, dir, ladoPrefixValue(prefix, "GH_REPO"))
		case "glab":
			g.checkGlab(args, dir)
		case "bash", "sh", "zsh", "dash", "ksh":
			if script, ok := ladoShellScriptArg(args); ok {
				if why := g.check(script, dir, depth+1); why != "" {
					return why
				}
			}
		case "eval":
			if why := g.check(strings.Join(args, " "), dir, depth+1); why != "" {
				return why
			}
		}
	}
	for _, nested := range parsed.nested {
		if why := g.check(nested, cwd, depth+1); why != "" {
			return why
		}
	}
	return ""
}

// ladoMentionsIssueWrite reports whether a command the guard cannot read may
// write an issue with gh or glab.
func ladoMentionsIssueWrite(command string) bool {
	lower := strings.ToLower(command)
	if !strings.Contains(lower, "gh ") && !strings.Contains(lower, "glab ") {
		return false
	}
	if strings.Contains(lower, "api") && strings.Contains(lower, "issues/") {
		return true
	}
	if !strings.Contains(lower, "issue") {
		return false
	}
	for _, verb := range []string{"comment", "note", "edit", "update", "close", "reopen"} {
		if strings.Contains(lower, verb) {
			return true
		}
	}
	return false
}

// ladoPrefixValue returns the value an assignment NAME=value before the
// program gives name, or "".
func ladoPrefixValue(prefix []string, name string) string {
	value := ""
	for _, w := range prefix {
		if v, ok := strings.CutPrefix(w, name+"="); ok {
			value = v
		}
	}
	return value
}

// ladoCLIFlag is one option of a gh or glab command; key names it in
// ladoCLIArgs.flags.
type ladoCLIFlag struct {
	key   string
	value bool
	names []string
}

// ladoCLIArgs is a gh or glab command line read with its options.
type ladoCLIArgs struct {
	positional []string
	flags      map[string][]string
}

func (a ladoCLIArgs) has(keys ...string) bool {
	for _, key := range keys {
		if _, ok := a.flags[key]; ok {
			return true
		}
	}
	return false
}

func (a ladoCLIArgs) last(key string) string {
	values := a.flags[key]
	if len(values) == 0 {
		return ""
	}
	return values[len(values)-1]
}

// ladoParseCLIArgs reads args as pflag does: --name value, --name=value,
// -x value and -xvalue for the options spec gives a value, and every other
// word starting with - as an option without one.
func ladoParseCLIArgs(args []string, spec []ladoCLIFlag) ladoCLIArgs {
	find := func(name string) (ladoCLIFlag, bool) {
		for _, f := range spec {
			if slices.Contains(f.names, name) {
				return f, true
			}
		}
		return ladoCLIFlag{}, false
	}
	out := ladoCLIArgs{flags: map[string][]string{}}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			out.positional = append(out.positional, args[i+1:]...)
			return out
		case strings.HasPrefix(a, "--"):
			name, value, hasValue := strings.Cut(a, "=")
			f, ok := find(name)
			if !ok {
				continue
			}
			if f.value && !hasValue && i+1 < len(args) {
				i++
				value = args[i]
			}
			out.flags[f.key] = append(out.flags[f.key], value)
		case strings.HasPrefix(a, "-") && len(a) > 1:
			f, ok := find(a[:2])
			if !ok {
				continue
			}
			value := ""
			if f.value {
				value = a[2:]
				if value == "" && i+1 < len(args) {
					i++
					value = args[i]
				}
				value = strings.TrimPrefix(value, "=")
			}
			out.flags[f.key] = append(out.flags[f.key], value)
		default:
			out.positional = append(out.positional, a)
		}
	}
	return out
}

var (
	ladoRepoFlag = ladoCLIFlag{key: "repo", value: true, names: []string{"-R", "--repo"}}

	ladoGHIssueFlags = map[string][]ladoCLIFlag{
		"comment": {
			ladoRepoFlag,
			{key: "body", value: true, names: []string{"-b", "--body"}},
			{key: "body-file", value: true, names: []string{"-F", "--body-file"}},
		},
		"close": {
			ladoRepoFlag,
			{key: "comment", value: true, names: []string{"-c", "--comment"}},
			{key: "reason", value: true, names: []string{"-r", "--reason"}},
			{key: "duplicate-of", value: true, names: []string{"--duplicate-of"}},
		},
		"reopen": {
			ladoRepoFlag,
			{key: "comment", value: true, names: []string{"-c", "--comment"}},
		},
		"edit": {
			ladoRepoFlag,
			{key: "title", value: true, names: []string{"-t", "--title"}},
			{key: "body", value: true, names: []string{"-b", "--body"}},
			{key: "body-file", value: true, names: []string{"-F", "--body-file"}},
			{key: "milestone", value: true, names: []string{"-m", "--milestone"}},
			{key: "add-assignee", value: true, names: []string{"--add-assignee"}},
			{key: "remove-assignee", value: true, names: []string{"--remove-assignee"}},
			{key: "add-label", value: true, names: []string{"--add-label"}},
			{key: "remove-label", value: true, names: []string{"--remove-label"}},
			{key: "add-project", value: true, names: []string{"--add-project"}},
			{key: "remove-project", value: true, names: []string{"--remove-project"}},
		},
	}

	ladoGlabIssueFlags = map[string][]ladoCLIFlag{
		"note": {
			ladoRepoFlag,
			{key: "message", value: true, names: []string{"-m", "--message"}},
		},
		"update": {
			ladoRepoFlag,
			{key: "title", value: true, names: []string{"-t", "--title"}},
			{key: "description", value: true, names: []string{"-d", "--description"}},
			{key: "assignee", value: true, names: []string{"-a", "--assignee"}},
			{key: "label", value: true, names: []string{"-l", "--label"}},
			{key: "unlabel", value: true, names: []string{"-u", "--unlabel"}},
			{key: "milestone", value: true, names: []string{"-m", "--milestone"}},
			{key: "due-date", value: true, names: []string{"--due-date"}},
			{key: "weight", value: true, names: []string{"-w", "--weight"}},
			{key: "linked-mr", value: true, names: []string{"--linked-mr"}},
		},
	}

	ladoAPIFlags = []ladoCLIFlag{
		{key: "method", value: true, names: []string{"-X", "--method"}},
		{key: "raw-field", value: true, names: []string{"-f", "--raw-field"}},
		{key: "field", value: true, names: []string{"-F", "--field"}},
		{key: "input", value: true, names: []string{"--input"}},
		{key: "header", value: true, names: []string{"-H", "--header"}},
		{key: "jq", value: true, names: []string{"-q", "--jq"}},
		{key: "template", value: true, names: []string{"-t", "--template"}},
		{key: "preview", value: true, names: []string{"-p", "--preview"}},
		{key: "hostname", value: true, names: []string{"--hostname"}},
		{key: "cache", value: true, names: []string{"--cache"}},
		{key: "output", value: true, names: []string{"--output"}},
	}
)

// checkGH reads gh args run in dir; envRepo is GH_REPO before the program.
func (g *ladoIssueGuard) checkGH(args []string, dir, envRepo string) {
	head := ladoParseCLIArgs(args, []ladoCLIFlag{ladoRepoFlag})
	if len(head.positional) > 0 && head.positional[0] == "api" {
		g.checkAPI(ladoIssueProviderGitHub, ladoParseCLIArgs(args, ladoAPIFlags), dir)
		return
	}
	if len(head.positional) < 2 || head.positional[0] != "issue" {
		return
	}
	verb := head.positional[1]
	spec, ok := ladoGHIssueFlags[verb]
	if !ok {
		return
	}
	parsed := ladoParseCLIArgs(args, spec)
	action := ""
	switch verb {
	case "comment":
		action = ladoIssueActionComment
	case "close", "reopen":
		if parsed.has("comment") {
			action = ladoIssueActionComment
		}
	case "edit":
		if parsed.has("title", "body", "body-file") {
			action = ladoIssueActionEdit
		}
	}
	if action == "" {
		return
	}
	repo := ladoRepoArg(ladoIssueProviderGitHub, parsed.last("repo"))
	if repo == "" {
		repo = ladoRepoArg(ladoIssueProviderGitHub, envRepo)
	}
	for _, ref := range parsed.positional[2:] {
		number, refRepo := ladoGitHubIssueRef(ref)
		if number == 0 {
			continue
		}
		if refRepo == "" {
			refRepo = repo
		}
		g.add(ladoIssueProviderGitHub, refRepo, true, number, action, dir)
	}
}

// checkGlab reads glab args run in dir.
func (g *ladoIssueGuard) checkGlab(args []string, dir string) {
	head := ladoParseCLIArgs(args, []ladoCLIFlag{ladoRepoFlag})
	if len(head.positional) > 0 && head.positional[0] == "api" {
		g.checkAPI(ladoIssueProviderGitLab, ladoParseCLIArgs(args, ladoAPIFlags), dir)
		return
	}
	if len(head.positional) < 2 || head.positional[0] != "issue" {
		return
	}
	verb := head.positional[1]
	var parsed ladoCLIArgs
	action := ""
	switch verb {
	case "note", "comment":
		parsed = ladoParseCLIArgs(args, ladoGlabIssueFlags["note"])
		action = ladoIssueActionComment
	case "update":
		parsed = ladoParseCLIArgs(args, ladoGlabIssueFlags["update"])
		if parsed.has("title", "description") {
			action = ladoIssueActionEdit
		}
	}
	if action == "" {
		return
	}
	refs := parsed.positional[2:]
	if action == ladoIssueActionComment && len(refs) > 0 && refs[0] == "create" {
		refs = refs[1:]
	}
	if len(refs) == 0 {
		return
	}
	number, refRepo := ladoGitLabIssueRef(refs[0])
	if number == 0 {
		return
	}
	if refRepo == "" {
		refRepo = ladoRepoArg(ladoIssueProviderGitLab, parsed.last("repo"))
	}
	g.add(ladoIssueProviderGitLab, refRepo, true, number, action, dir)
}

// checkAPI reads gh api or glab api: a comment written to an issue, or the
// issue itself changed.
func (g *ladoIssueGuard) checkAPI(provider string, parsed ladoCLIArgs, dir string) {
	if len(parsed.positional) < 2 {
		return
	}
	method := strings.ToUpper(strings.TrimSpace(parsed.last("method")))
	if method == "" {
		method = "GET"
		if parsed.has("raw-field", "field", "input") {
			method = "POST"
		}
	}
	if method == "GET" || method == "HEAD" {
		return
	}
	segs := ladoAPIPathSegments(parsed.positional[1])
	switch provider {
	case ladoIssueProviderGitHub:
		if len(segs) >= 2 && segs[0] == "api" && segs[1] == "v3" {
			segs = segs[2:]
		}
		if len(segs) < 5 || segs[0] != "repos" || segs[3] != "issues" {
			return
		}
		number := ladoIssueNumber(segs[4])
		if number == 0 {
			return
		}
		repo := segs[1] + "/" + segs[2]
		if strings.ContainsAny(repo, "{}:") {
			repo = "" // {owner}/{repo}: gh fills in the current repository.
		}
		if action := ladoAPIAction(segs[5:], "comments", method, "PATCH"); action != "" {
			g.add(provider, repo, true, number, action, dir)
		}
	case ladoIssueProviderGitLab:
		if len(segs) >= 2 && segs[0] == "api" && segs[1] == "v4" {
			segs = segs[2:]
		}
		if len(segs) < 4 || segs[0] != "projects" || segs[2] != "issues" {
			return
		}
		number := ladoIssueNumber(segs[3])
		if number == 0 {
			return
		}
		repo, fromCwd := "", true
		switch id, err := url.PathUnescape(segs[1]); {
		case strings.HasPrefix(segs[1], ":"):
			// :id, :fullpath: glab fills in the current repository.
		case err == nil && strings.Contains(id, "/"):
			repo = strings.Trim(id, "/")
		default:
			// A numeric project id names a project the guard cannot tell
			// from here, so the issue is checked by its number alone.
			fromCwd = false
		}
		if action := ladoAPIAction(segs[4:], "notes", method, "PUT"); action != "" {
			g.add(provider, repo, fromCwd, number, action, dir)
		}
	}
}

// ladoAPIAction is the issue write of an API call whose path goes on with
// rest past the issue number: a comment when rest is the comments collection
// and the method writes, an edit when rest is empty and the method is edit.
func ladoAPIAction(rest []string, comments, method, edit string) string {
	switch {
	case len(rest) == 1 && rest[0] == comments:
		return ladoIssueActionComment
	case len(rest) == 0 && method == edit:
		return ladoIssueActionEdit
	}
	return ""
}

// ladoAPIPathSegments splits an API endpoint into its path segments, with a
// full URL's scheme and host and the query dropped.
func ladoAPIPathSegments(endpoint string) []string {
	if strings.Contains(endpoint, "://") {
		if u, err := url.Parse(endpoint); err == nil {
			endpoint = u.EscapedPath()
		}
	}
	endpoint, _, _ = strings.Cut(endpoint, "?")
	endpoint = strings.Trim(endpoint, "/")
	if endpoint == "" {
		return nil
	}
	return strings.Split(endpoint, "/")
}

// ladoIssueNumber reads an issue number: 134 or #134; 0 for anything else.
func ladoIssueNumber(s string) int {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if s == "" || strings.Trim(s, "0123456789") != "" {
		return 0
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// ladoGitHubIssueRef reads gh's issue argument: a number, or an issue URL
// that also names the repository.
func ladoGitHubIssueRef(ref string) (int, string) {
	if !strings.Contains(ref, "://") {
		return ladoIssueNumber(ref), ""
	}
	u, err := url.Parse(ref)
	if err != nil {
		return 0, ""
	}
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(segs) < 4 || segs[2] != "issues" {
		return 0, ""
	}
	return ladoIssueNumber(segs[3]), segs[0] + "/" + segs[1]
}

// ladoGitLabIssueRef reads glab's issue argument: a number, or an issue URL
// (https://host/group/project/-/issues/7) that also names the project.
func ladoGitLabIssueRef(ref string) (int, string) {
	if !strings.Contains(ref, "://") {
		return ladoIssueNumber(ref), ""
	}
	u, err := url.Parse(ref)
	if err != nil {
		return 0, ""
	}
	project, rest, ok := strings.Cut(strings.Trim(u.Path, "/"), "/-/issues/")
	if !ok {
		return 0, ""
	}
	number, _, _ := strings.Cut(rest, "/")
	return ladoIssueNumber(number), strings.Trim(project, "/")
}

// ladoRepoArg reads a -R/--repo or GH_REPO value: owner/repo, HOST/owner/repo
// or a URL on GitHub; group/project, HOST/group/project or a URL on GitLab.
func ladoRepoArg(provider, value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if strings.Contains(value, "://") {
		u, err := url.Parse(value)
		if err != nil {
			return ""
		}
		value = u.Path
	}
	segs := strings.Split(strings.Trim(strings.TrimSuffix(strings.Trim(value, "/"), ".git"), "/"), "/")
	switch {
	case provider == ladoIssueProviderGitHub && len(segs) >= 2:
		segs = segs[len(segs)-2:]
	case provider == ladoIssueProviderGitLab && len(segs) >= 3 && strings.Contains(segs[0], "."):
		segs = segs[1:] // a host first
	}
	if len(segs) < 2 || slices.Contains(segs, "") {
		return ""
	}
	return strings.Join(segs, "/")
}

// ladoRemoteRepo reads the repository path of a remote URL: owner/repo on
// GitHub, the project's full path on GitLab; "" for a local path.
func ladoRemoteRepo(remote string) string {
	remote = strings.TrimSpace(remote)
	var p string
	switch {
	case strings.Contains(remote, "://"):
		u, err := url.Parse(remote)
		if err != nil || u.Host == "" {
			return ""
		}
		p = u.Path
	default:
		// scp-like: [user@]host:path. A colon after a slash is a local path,
		// and so is a Windows drive letter (C:/repos/r).
		colon := strings.Index(remote, ":")
		if colon <= 1 || strings.ContainsAny(remote[:colon], `/\`) {
			return ""
		}
		p = remote[colon+1:]
	}
	p = strings.Trim(strings.TrimSuffix(strings.Trim(p, "/"), ".git"), "/")
	if !strings.Contains(p, "/") {
		return ""
	}
	return p
}

// add records a write. With repo "" and fromCwd, the repository is the one
// the origin remote of dir names.
func (g *ladoIssueGuard) add(provider, repo string, fromCwd bool, number int, action, dir string) {
	if repo == "" && fromCwd {
		repo = ladoRemoteRepo(ladoConfigValue(g.config(dir), "remote.origin.url"))
	}
	write := ladoIssueWrite{Provider: provider, Repo: repo, Number: number, Action: action}
	if !slices.Contains(g.writes, write) {
		g.writes = append(g.writes, write)
	}
}

func (g *ladoIssueGuard) config(dir string) map[string][]string {
	if dir == "" {
		return nil
	}
	config, ok := g.configs[dir]
	if !ok {
		config = g.git.Config(dir)
		g.configs[dir] = config
	}
	return config
}
