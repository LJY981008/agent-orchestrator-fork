package cli

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

func workerAutomationPayload(tool string, input map[string]any) []byte {
	payload, _ := json.Marshal(map[string]any{"tool_name": tool, "cwd": "/tmp", "tool_input": input})
	return payload
}

func bashPayload(command string) []byte {
	return workerAutomationPayload("Bash", map[string]any{"command": command})
}

// The guard refuses pushes, PRs and MRs, API calls that are not GET, GraphQL,
// ao commands and AO tools outside the allowed ones (#164, acceptance 4).
func TestWorkerAutomationGuardDecides(t *testing.T) {
	deniedCommands := []string{
		"git push origin HEAD:refs/heads/x",
		"git -C repo push",
		"git -c push.default=current push",
		"git -c alias.up=push up",
		"git push",
		"gh pr create --fill",
		"gh -R o/r pr create",
		"gh pr merge 1",
		"glab mr create",
		"glab mr merge 1",
		"gh api -X POST repos/o/r/pulls",
		"gh api -X PUT repos/o/r/contents/a.txt",
		"gh api -X POST repos/o/r/git/refs",
		"gh api --method=PATCH repos/o/r",
		"gh api -XDELETE repos/o/r/git/refs/heads/x",
		"gh api repos/o/r/pulls -f title=x",
		"gh api repos/o/r/contents/a.txt --input body.json",
		"gh api repos/o/r/issues -Ftitle=x",
		"gh api graphql -f query='mutation{x}'",
		"gh api graphql -f query='query{viewer{login}}'",
		"gh api -X GET https://api.github.com/graphql",
		"glab api -X POST projects/1/merge_requests",
		"glab api projects/1/repository/files/a --field content=x",
		"ao spawn --orchestrator x",
		"ao send --session s --message m",
		"ao session claim-pr 12",
		"ao pr merge 12",
		"ao automation update a",
		"ao lado relay x",
		"/usr/local/bin/ao spawn x",
		"bash -c 'git push'",
		"sh -c \"ao send --session s --message m\"",
		"eval git push origin x",
		"echo $(git push origin x)",
		"cd repo && git push origin HEAD",
		"env FOO=1 git push",
		"git push 'unfinished",
		"echo 'ao spawn",
	}
	for _, command := range deniedCommands {
		reason := ladoWorkerAutomationDecision(bashPayload(command))
		if !strings.HasPrefix(reason, "LADO worker automation:") {
			t.Errorf("%q: reason %q, want a refusal", command, reason)
		}
	}
	for _, tool := range []string{"mcp__ao__pr_claim", "mcp__ao__call", "mcp__ao__session_spawn", "mcp__ao__session_send", "mcp__ao__automation_create", "mcp__ao__automation_update", "mcp__ao__review_trigger"} {
		reason := ladoWorkerAutomationDecision(workerAutomationPayload(tool, map[string]any{}))
		if !strings.HasPrefix(reason, "LADO worker automation:") || !strings.Contains(reason, tool) {
			t.Errorf("%s: reason %q, want a refusal naming it", tool, reason)
		}
	}

	allowedCommands := []string{
		"psql -c 'select 1'",
		"python3 -P check.py",
		"docker ps",
		"gh pr view 1",
		"gh api repos/o/r/pulls",
		"gh api -X GET repos/o/r/pulls -f state=open",
		"gh api repos/o/r/pulls --jq '.[].title' -H 'Accept: application/json'",
		"glab api projects/1/merge_requests",
		"ao report --done --note x",
		"ao artifact add /tmp/a",
		"ao render page.html",
		"ao --help",
		"git status && git log -5",
		"git fetch origin",
		"go test ./...",
		"curl -s https://example.com",
		"echo aorta",
		"cat file | grep push",
	}
	for _, command := range allowedCommands {
		if reason := ladoWorkerAutomationDecision(bashPayload(command)); reason != "" {
			t.Errorf("%q: refused with %q", command, reason)
		}
	}
	for _, tool := range append([]string{"mcp__claude-in-chrome__navigate", "mcp__claude-in-chrome__read_page", "Read", "Write", "WebFetch"}, domain.LadoWorkerAutomationAOTools...) {
		if reason := ladoWorkerAutomationDecision(workerAutomationPayload(tool, map[string]any{"file_path": "/tmp/x"})); reason != "" {
			t.Errorf("%s: refused with %q", tool, reason)
		}
	}
	if reason := ladoWorkerAutomationDecision([]byte("not json")); reason != "" {
		t.Errorf("unreadable payload refused with %q", reason)
	}
}

// workerAutomationHook runs AO's Claude Code hook for a tool call and returns
// its output; marked says whether the session is a worker automation.
func workerAutomationHook(t *testing.T, event string, payload []byte, marked bool) string {
	t.Helper()
	t.Setenv("AO_SESSION_ID", "demo-1")
	t.Setenv("AO_REVIEW_SESSION_ID", "")
	t.Setenv(domain.LadoPlanWorkerEnv, "")
	t.Setenv(domain.LadoWorkerEnv, "")
	value := ""
	if marked {
		value = "1"
	}
	t.Setenv(domain.LadoWorkerAutomationEnv, value)
	cfg := setConfigEnv(t)
	srv, _ := activityServer(t, http.StatusOK, `{"ok":true}`)
	writeRunFileFor(t, cfg, srv)
	out, errOut, err := executeCLI(t, Deps{In: strings.NewReader(string(payload)), ProcessAlive: func(int) bool { return true }}, "hooks", "claude-code", event)
	if err != nil {
		t.Fatalf("hooks: %v\nstderr=%s", err, errOut)
	}
	return out
}

// A worker automation session's PreToolUse and PermissionRequest hooks deny a
// refused call with the reason; an allowed call and an unmarked session get
// no output.
func TestHooksWorkerAutomationGuard(t *testing.T) {
	res := decodeHookDecision(t, workerAutomationHook(t, "pre-tool-use", bashPayload("git push origin HEAD:refs/heads/x"), true))
	if res.HookSpecificOutput.HookEventName != "PreToolUse" || res.HookSpecificOutput.PermissionDecision != "deny" ||
		!strings.HasPrefix(res.HookSpecificOutput.Reason, "LADO worker automation:") {
		t.Fatalf("pre-tool-use decision %+v", res.HookSpecificOutput)
	}
	res = decodeHookDecision(t, workerAutomationHook(t, "permission-request", workerAutomationPayload("mcp__ao__session_spawn", map[string]any{}), true))
	if res.HookSpecificOutput.HookEventName != "PermissionRequest" || res.HookSpecificOutput.Decision.Behavior != "deny" ||
		!strings.HasPrefix(res.HookSpecificOutput.Decision.Message, "LADO worker automation:") {
		t.Fatalf("permission-request decision %+v", res.HookSpecificOutput)
	}
	for _, payload := range [][]byte{
		bashPayload("psql -c 'select 1'"),
		bashPayload("ao report --done --note x"),
		workerAutomationPayload("mcp__ao__report", map[string]any{}),
		workerAutomationPayload("mcp__claude-in-chrome__navigate", map[string]any{"url": "https://example.com"}),
	} {
		if out := workerAutomationHook(t, "pre-tool-use", payload, true); strings.TrimSpace(out) != "" {
			t.Errorf("%s: output %q, want none", payload, out)
		}
	}
	if out := workerAutomationHook(t, "pre-tool-use", bashPayload("git push origin HEAD:refs/heads/x"), false); strings.TrimSpace(out) != "" {
		t.Fatalf("an unmarked session got %q", out)
	}
}
