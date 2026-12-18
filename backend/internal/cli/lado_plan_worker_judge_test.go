package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// A judge's Bash calls pass only as the plan worker's read-only commands or
// as the submit command in domain's grammar, one command whose here-document
// delimiter line comes once, last (#122).
func TestLadoJudgeCommandDecision(t *testing.T) {
	complete := domain.LadoCompletionSubmitExample("lado-completion-abc", domain.LadoCompletionResultComplete)
	incomplete := domain.LadoCompletionSubmitExample("lado-completion-abc", domain.LadoCompletionResultIncomplete)
	cases := []struct {
		name    string
		command string
		allow   bool
	}{
		{"complete example", complete, true},
		{"incomplete example", incomplete, true},
		{"example with trailing newline", complete + "\n", true},
		{"own delimiter", "ao lado completion submit --check lado-completion-abc <<'EOF'\n{\"result\":\"complete\"}\nEOF", true},
		{"git log", "git log --oneline -20", true},
		{"git show head path", "git show 0123456789abcdef0123456789abcdef01234567:backend/main.go", true},
		{"git diff base head", "git diff 0123456789abcdef0123456789abcdef01234567 89abcdef0123456789abcdef0123456789abcdef -- backend", true},
		{"git diff piped", "git diff --stat a b | grep lado | wc -l", true},
		{"git status", "git status --short", true},
		{"gh pr diff", "gh pr diff 12", true},

		{"unquoted delimiter", "ao lado completion submit --check lado-completion-abc <<EOF\n{}\nEOF", false},
		{"dash here-document", "ao lado completion submit --check lado-completion-abc <<-'EOF'\n{}\nEOF", false},
		{"no check", "ao lado completion submit <<'EOF'\n{}\nEOF", false},
		{"check id with slash", "ao lado completion submit --check a/b <<'EOF'\n{}\nEOF", false},
		{"command after delimiter", complete + "\nrm -rf /", false},
		{"delimiter twice", "ao lado completion submit --check c <<'EOF'\n{}\nEOF\nmore\nEOF", false},
		{"list on head line", "ao lado completion submit --check c <<'EOF' && rm x\n{}\nEOF", false},
		{"redirection on head line", "ao lado completion submit --check c <<'EOF' > out\n{}\nEOF", false},
		{"carriage return", "ao lado completion submit --check c <<'EOF'\r\n{}\r\nEOF", false},
		{"piped submit", "printf '%s' '{}' | ao lado completion submit --check c", false},
		{"one line submit", "ao lado completion submit --check c", false},
		{"plan submit", "ao lado plan submit --request lado-plan-request-1 <<'EOF'\nplan\nEOF", false},
		{"critique submit", "ao lado plan critique submit --request r <<'EOF'\n{}\nEOF", false},
		{"knowledge write", "ao lado knowledge write --note a <<'LADO_NOTE_EOF'\nx\nLADO_NOTE_EOF", false},
		{"knowledge confirm", "ao lado knowledge confirm --note a --base 5", false},
		{"ao report", "ao report --done --note finished", false},
		{"git commit", "git commit -m wip", false},
		{"git push", "git push origin HEAD", false},
		{"git output", "git diff --output=/tmp/x", false},
		{"redirection", "git log > out.txt", false},
		{"stderr redirection", "git log 2>&1", false},
		{"list", "git log; rm -rf /", false},
		{"and list", "git log && echo hi", false},
		{"tee", "git log | tee out.txt", false},
		{"go test", "go test ./...", false},
		{"cat", "cat README.md", false},
		{"cat into a file", "cat > /tmp/v.json <<'EOF'\n{}\nEOF", false},
		{"gh pr create", "gh pr create --fill", false},
		{"empty", "", false},
	}
	for _, tc := range cases {
		if got := ladoJudgeCommand(tc.command); got != tc.allow {
			t.Errorf("%s: %q allowed = %v, want %v", tc.name, tc.command, got, tc.allow)
		}
	}
}

// A judge reads and keeps its to-do list without a check; every file write
// and anything else is refused.
func TestLadoJudgeToolDecision(t *testing.T) {
	bash := func(command string) string {
		raw, _ := json.Marshal(map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": command}})
		return string(raw)
	}
	cases := []struct {
		payload string
		allow   bool
	}{
		{`{"tool_name":"Read","tool_input":{"file_path":"a.go"}}`, true},
		{`{"tool_name":"Grep","tool_input":{"pattern":"x"}}`, true},
		{`{"tool_name":"Glob","tool_input":{"pattern":"*.go"}}`, true},
		{`{"tool_name":"LS","tool_input":{}}`, true},
		{`{"tool_name":"TodoWrite","tool_input":{}}`, true},
		{bash(domain.LadoCompletionSubmitExample("lado-completion-abc", domain.LadoCompletionResultIncomplete)), true},
		{bash("git log -5"), true},
		{`{"tool_name":"Write","tool_input":{"file_path":"a.go","content":"x"}}`, false},
		{`{"tool_name":"Edit","tool_input":{"file_path":"a.go"}}`, false},
		{`{"tool_name":"MultiEdit","tool_input":{"file_path":"a.go"}}`, false},
		{`{"tool_name":"NotebookEdit","tool_input":{}}`, false},
		{`{"tool_name":"NotebookRead","tool_input":{}}`, false},
		{`{"tool_name":"WebFetch","tool_input":{"url":"https://example.com"}}`, false},
		{`{"tool_name":"Task","tool_input":{}}`, false},
		{bash("git commit -am x"), false},
		{bash("git log; git push"), false},
		{`not json`, false},
	}
	for _, tc := range cases {
		if got := ladoJudgeToolDecision([]byte(tc.payload)); got != tc.allow {
			t.Errorf("%s allowed = %v, want %v", tc.payload, got, tc.allow)
		}
	}
}

// The hook takes the judge's path first: a judge gets its decision and
// refusal, a gardener and a plan worker keep theirs, and a session that
// carries the judge's mark beside a gardener's or a read-only automation's
// is refused every call.
func TestAnswerLadoPlanWorkerJudgeBranchOrder(t *testing.T) {
	submit := mustJSON(t, map[string]any{"tool_name": "Bash", "tool_input": map[string]any{
		"command": domain.LadoCompletionSubmitExample("lado-completion-abc", domain.LadoCompletionResultComplete)}})
	confirm := mustJSON(t, map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": "ao lado knowledge confirm --note a --base 5"}})
	planSubmit := mustJSON(t, map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": "ao lado plan submit --request r <<'EOF'\nplan\nEOF"}})
	read := `{"tool_name":"Read","tool_input":{"file_path":"a.go"}}`
	cases := []struct {
		name                         string
		judge, gardener, automation  bool
		event, payload, want, reason string
	}{
		{"judge submit", true, false, false, "pre-tool-use", submit, "allow", "LADO completion judge"},
		{"judge read", true, false, false, "pre-tool-use", read, "allow", "LADO completion judge"},
		{"judge knowledge", true, false, false, "pre-tool-use", confirm, "deny", "LADO completion judge: you are read-only"},
		{"judge plan submit", true, false, false, "pre-tool-use", planSubmit, "deny", "LADO completion judge: you are read-only"},
		{"judge prompt", true, false, false, "permission-request", `{"tool_name":"Write","tool_input":{}}`, "deny", "LADO completion judge"},
		{"judge prompt for a read", true, false, false, "permission-request", read, "allow", ""},
		{"judge and gardener read", true, true, false, "pre-tool-use", read, "deny", "marked as a judge and as another"},
		{"judge and gardener knowledge", true, true, false, "pre-tool-use", confirm, "deny", "marked as a judge and as another"},
		{"judge and automation read", true, false, true, "pre-tool-use", read, "deny", "marked as a judge and as another"},
		{"judge and gardener prompt", true, true, false, "permission-request", read, "deny", "marked as a judge and as another"},
		{"gardener submit", false, true, false, "pre-tool-use", submit, "deny", "LADO knowledge gardener"},
		{"gardener confirm", false, true, false, "pre-tool-use", confirm, "allow", "gardener"},
		{"plan worker verdict", false, false, false, "pre-tool-use", submit, "deny", "LADO plan worker"},
		{"plan worker plan submit", false, false, false, "pre-tool-use", planSubmit, "allow", "plan worker"},
	}
	flag := func(on bool) string {
		if on {
			return "1"
		}
		return ""
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(domain.LadoCompletionJudgeEnv, flag(tc.judge))
			t.Setenv(domain.LadoKnowledgeGardenerEnv, flag(tc.gardener))
			t.Setenv(domain.LadoReadOnlyAutomationEnv, flag(tc.automation))
			var out bytes.Buffer
			if _, err := answerLadoPlanWorker(&out, tc.event, []byte(tc.payload)); err != nil {
				t.Fatal(err)
			}
			var res struct {
				HookSpecificOutput struct {
					PermissionDecision string `json:"permissionDecision"`
					Reason             string `json:"permissionDecisionReason"`
					Decision           struct {
						Behavior string `json:"behavior"`
						Message  string `json:"message"`
					} `json:"decision"`
				} `json:"hookSpecificOutput"`
			}
			if err := json.Unmarshal(out.Bytes(), &res); err != nil {
				t.Fatal(err)
			}
			got, text := res.HookSpecificOutput.PermissionDecision, res.HookSpecificOutput.Reason
			if tc.event == "permission-request" {
				got, text = res.HookSpecificOutput.Decision.Behavior, res.HookSpecificOutput.Decision.Message
			}
			if got != tc.want || !strings.Contains(text, tc.reason) {
				t.Fatalf("decision = %q %q, want %q with %q", got, text, tc.want, tc.reason)
			}
		})
	}
}

// A judge runs in the rules' ceiling, bypass-permissions included. Claude
// Code then sends no PermissionRequest, but PreToolUse still runs through AO's
// hook command, and the judge's decision holds there.
func TestHooksKeepAJudgeReadOnlyInBypassMode(t *testing.T) {
	for _, tc := range []struct {
		name  string
		tool  string
		input map[string]any
		want  string
	}{
		{"write", "Write", map[string]any{"file_path": "a.go", "content": "x"}, "deny"},
		{"edit", "Edit", map[string]any{"file_path": "a.go"}, "deny"},
		{"commit", "Bash", map[string]any{"command": "git commit -am change"}, "deny"},
		{"report", "Bash", map[string]any{"command": "ao report --done --note x"}, "deny"},
		{"verdict", "Bash", map[string]any{"command": domain.LadoCompletionSubmitExample("lado-completion-abc", domain.LadoCompletionResultComplete)}, "allow"},
		{"read", "Read", map[string]any{"file_path": "a.go"}, "allow"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AO_SESSION_ID", "demo-judge-1")
			t.Setenv("AO_REVIEW_SESSION_ID", "")
			t.Setenv(domain.LadoPlanWorkerEnv, "1")
			t.Setenv(domain.LadoCompletionJudgeEnv, "1")
			t.Setenv(domain.LadoKnowledgeGardenerEnv, "")
			t.Setenv(domain.LadoReadOnlyAutomationEnv, "")
			cfg := setConfigEnv(t)
			srv, _ := activityServer(t, http.StatusOK, `{"ok":true}`)
			writeRunFileFor(t, cfg, srv)
			payload, _ := json.Marshal(map[string]any{"tool_name": tc.tool, "tool_input": tc.input, "permission_mode": "bypassPermissions"})
			out, errOut, err := executeCLI(t, Deps{In: strings.NewReader(string(payload)), ProcessAlive: func(int) bool { return true }}, "hooks", "claude-code", "pre-tool-use")
			if err != nil {
				t.Fatalf("hooks: %v\nstderr=%s", err, errOut)
			}
			res := decodeHookDecision(t, out)
			if res.HookSpecificOutput.PermissionDecision != tc.want || !strings.Contains(res.HookSpecificOutput.Reason, "LADO completion judge") {
				t.Fatalf("decision %+v, want %s from the judge's hook", res.HookSpecificOutput, tc.want)
			}
		})
	}
}

// A refused judge reads the submit command's form and that reports and
// knowledge commands are not for it.
func TestLadoJudgeDenyMessageNamesTheSubmitForm(t *testing.T) {
	for _, want := range []string{domain.LadoCompletionSubmitUsage(), "ao report", "ao lado knowledge", "ao lado plan submit"} {
		if !strings.Contains(ladoJudgeDenyMessage, want) {
			t.Errorf("deny message lacks %q", want)
		}
	}
}

// The read-only LADO roles never reach the isolated browser (#189): a plan
// worker, its critic (the same hook), a gardener and a judge are each refused
// `ao lado browser`, both when Claude asks first and in bypass mode.
func TestReadOnlyLadoRolesAreRefusedTheBrowser(t *testing.T) {
	roles := []struct {
		name               string
		gardener, judge    bool
		wantReasonFragment string
	}{
		{"plan worker", false, false, "LADO plan worker"},
		{"critic", false, false, "LADO plan worker"},
		{"gardener", true, false, "LADO knowledge gardener"},
		{"judge", false, true, "LADO completion judge"},
	}
	flag := func(on bool) string {
		if on {
			return "1"
		}
		return ""
	}
	commands := []string{
		"ao lado browser open http://127.0.0.1:5199",
		"ao lado browser setup",
		"ao lado browser screenshot --filename /tmp/x.png",
		"AO_LADO_BROWSER=1 ao lado browser open http://127.0.0.1:5199",
	}
	for _, role := range roles {
		for _, command := range commands {
			for _, event := range []string{"pre-tool-use", "permission-request"} {
				t.Run(role.name+"/"+event+"/"+command, func(t *testing.T) {
					t.Setenv(domain.LadoCompletionJudgeEnv, flag(role.judge))
					t.Setenv(domain.LadoKnowledgeGardenerEnv, flag(role.gardener))
					t.Setenv(domain.LadoReadOnlyAutomationEnv, "")
					payload := mustJSON(t, map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": command}})
					var out bytes.Buffer
					if _, err := answerLadoPlanWorker(&out, event, []byte(payload)); err != nil {
						t.Fatal(err)
					}
					var res struct {
						HookSpecificOutput struct {
							PermissionDecision string `json:"permissionDecision"`
							Reason             string `json:"permissionDecisionReason"`
							Decision           struct {
								Behavior string `json:"behavior"`
								Message  string `json:"message"`
							} `json:"decision"`
						} `json:"hookSpecificOutput"`
					}
					if err := json.Unmarshal(out.Bytes(), &res); err != nil {
						t.Fatal(err)
					}
					got, text := res.HookSpecificOutput.PermissionDecision, res.HookSpecificOutput.Reason
					if event == "permission-request" {
						got, text = res.HookSpecificOutput.Decision.Behavior, res.HookSpecificOutput.Decision.Message
					}
					if got != "deny" || !strings.Contains(text, role.wantReasonFragment) {
						t.Fatalf("decision = %q %q, want deny with %q", got, text, role.wantReasonFragment)
					}
				})
			}
		}
	}
}
