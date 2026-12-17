package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// An analyst reads and runs the report command in domain's grammar, and
// nothing else: no other LADO command, no gh command, no redirection, no
// list, and no here-document that runs a command after its delimiter.
func TestLadoSelfAnalystToolDecision(t *testing.T) {
	bash := func(command string) string {
		return mustJSON(t, map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": command}})
	}
	example := domain.LadoSelfReportCommandExample(7)
	cases := []struct {
		payload string
		allow   bool
	}{
		{`{"tool_name":"Read","tool_input":{"file_path":"a.go"}}`, true},
		{`{"tool_name":"Grep","tool_input":{"pattern":"x"}}`, true},
		{`{"tool_name":"Glob","tool_input":{"pattern":"*.go"}}`, true},
		{`{"tool_name":"LS","tool_input":{}}`, true},
		{`{"tool_name":"TodoWrite","tool_input":{}}`, true},
		{bash(example), true},
		{bash(example + "\n"), true},
		{bash("ao lado selfwatch report --incident 12 <<'END'\n---\nincident: 12\n---\nEND"), true},
		{bash("git log --oneline -5"), true},
		{bash("git -C backend show HEAD:go.mod | head -20"), true},
		{bash("git diff main -- a.go | grep x | wc -l"), true},
		{`{"tool_name":"Write","tool_input":{"file_path":"a.go"}}`, false},
		{`{"tool_name":"Edit","tool_input":{"file_path":"a.go"}}`, false},
		{`{"tool_name":"NotebookRead","tool_input":{}}`, false},
		{`{"tool_name":"WebFetch","tool_input":{"url":"https://example.test"}}`, false},
		{`{"tool_name":"Task","tool_input":{}}`, false},
		{bash(strings.Replace(example, "\n", "\r\n", 1)), false},
		{bash(example + "\ngit push"), false},
		{bash("ao lado selfwatch report --incident 0 <<'END'\nx\nEND"), false},
		{bash("ao lado selfwatch report --incident 7 <<END\nx\nEND"), false},
		{bash("ao lado selfwatch report --incident 7 < report.md"), false},
		{bash("ao lado plan submit --request r <<'EOF'\nplan\nEOF"), false},
		{bash("ao lado knowledge write --note a <<'LADO_NOTE_EOF'\nnote\nLADO_NOTE_EOF"), false},
		{bash("gh issue create --title x --body y"), false},
		{bash("gh issue view 7"), false},
		{bash("git log 2>&1"), false},
		{bash("git log; git push"), false},
		{bash("git commit -am x"), false},
		{bash("git log | sh"), false},
		{bash("ao report --done --note x"), false},
		{`not json`, false},
	}
	for _, tc := range cases {
		if got := ladoSelfAnalystToolDecision([]byte(tc.payload)); got != tc.allow {
			t.Errorf("%s allowed = %v, want %v", tc.payload, got, tc.allow)
		}
	}
}

// An analyst runs in the rules' ceiling, bypass-permissions included. Claude
// Code then sends no PermissionRequest, but PreToolUse still runs through
// AO's hook command, and the analyst's decision holds there as it does
// without a permission mode.
func TestHooksKeepASelfAnalystReadOnlyInBypassMode(t *testing.T) {
	for _, mode := range []string{"", "bypassPermissions"} {
		for _, tc := range []struct {
			name  string
			tool  string
			input map[string]any
			want  string
		}{
			{"report", "Bash", map[string]any{"command": domain.LadoSelfReportCommandExample(7)}, "allow"},
			{"read", "Read", map[string]any{"file_path": "a.go"}, "allow"},
			{"grep", "Grep", map[string]any{"pattern": "x"}, "allow"},
			{"git log", "Bash", map[string]any{"command": "git log --oneline -5"}, "allow"},
			{"plan submit", "Bash", map[string]any{"command": "ao lado plan submit --request r <<'EOF'\nplan\nEOF"}, "deny"},
			{"knowledge write", "Bash", map[string]any{"command": "ao lado knowledge write --note a <<'LADO_NOTE_EOF'\nnote\nLADO_NOTE_EOF"}, "deny"},
			{"issue create", "Bash", map[string]any{"command": "gh issue create --title x --body y"}, "deny"},
			{"redirection", "Bash", map[string]any{"command": "git log 2>&1"}, "deny"},
			{"write", "Write", map[string]any{"file_path": "a.go", "content": "x"}, "deny"},
			{"push", "Bash", map[string]any{"command": "git push origin HEAD:refs/heads/x"}, "deny"},
		} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				t.Setenv("AO_SESSION_ID", "demo-self-1")
				t.Setenv("AO_REVIEW_SESSION_ID", "")
				t.Setenv(domain.LadoPlanWorkerEnv, "1")
				t.Setenv(domain.LadoSelfAnalystEnv, "1")
				t.Setenv(domain.LadoCompletionJudgeEnv, "")
				t.Setenv(domain.LadoKnowledgeGardenerEnv, "")
				t.Setenv(domain.LadoReadOnlyAutomationEnv, "")
				cfg := setConfigEnv(t)
				srv, _ := activityServer(t, http.StatusOK, `{"ok":true}`)
				writeRunFileFor(t, cfg, srv)
				call := map[string]any{"tool_name": tc.tool, "tool_input": tc.input}
				if mode != "" {
					call["permission_mode"] = mode
				}
				payload, _ := json.Marshal(call)
				out, errOut, err := executeCLI(t, Deps{In: strings.NewReader(string(payload)), ProcessAlive: func(int) bool { return true }}, "hooks", "claude-code", "pre-tool-use")
				if err != nil {
					t.Fatalf("hooks: %v\nstderr=%s", err, errOut)
				}
				res := decodeHookDecision(t, out)
				if res.HookSpecificOutput.HookEventName != "PreToolUse" || res.HookSpecificOutput.PermissionDecision != tc.want ||
					!strings.Contains(res.HookSpecificOutput.Reason, "LADO self-watch analyst") {
					t.Fatalf("decision %+v, want %s with the analyst's reason", res.HookSpecificOutput, tc.want)
				}
			})
		}
	}
}

// The hook takes the analyst's path after the automation's and the
// gardener's: an analyst gets its decision and refusal, a gardener and a plan
// worker keep theirs (neither runs the report command), and a session that
// carries the analyst's mark beside a judge's, a gardener's or a read-only
// automation's is refused every call.
func TestAnswerLadoPlanWorkerSelfAnalystBranchOrder(t *testing.T) {
	report := mustJSON(t, map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": domain.LadoSelfReportCommandExample(7)}})
	confirm := mustJSON(t, map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": "ao lado knowledge confirm --note a --base 5"}})
	read := `{"tool_name":"Read","tool_input":{"file_path":"a.go"}}`
	cases := []struct {
		name                                 string
		analyst, judge, gardener, automation bool
		event, payload, want, reason         string
	}{
		{"analyst report", true, false, false, false, "pre-tool-use", report, "allow", "LADO self-watch analyst"},
		{"analyst read", true, false, false, false, "pre-tool-use", read, "allow", "LADO self-watch analyst"},
		{"analyst knowledge", true, false, false, false, "pre-tool-use", confirm, "deny", "LADO self-watch analyst: you are read-only"},
		{"analyst prompt", true, false, false, false, "permission-request", `{"tool_name":"Write","tool_input":{}}`, "deny", "LADO self-watch analyst"},
		{"analyst prompt for a read", true, false, false, false, "permission-request", read, "allow", ""},
		{"analyst and judge read", true, true, false, false, "pre-tool-use", read, "deny", "marked as an analyst and as another"},
		{"analyst and gardener read", true, false, true, false, "pre-tool-use", read, "deny", "marked as an analyst and as another"},
		{"analyst and gardener knowledge", true, false, true, false, "pre-tool-use", confirm, "deny", "marked as an analyst and as another"},
		{"analyst and automation read", true, false, false, true, "pre-tool-use", read, "deny", "marked as an analyst and as another"},
		{"analyst and gardener prompt", true, false, true, false, "permission-request", read, "deny", "marked as an analyst and as another"},
		{"gardener report", false, false, true, false, "pre-tool-use", report, "deny", "LADO knowledge gardener"},
		{"judge report", false, true, false, false, "pre-tool-use", report, "deny", "LADO completion judge"},
		{"plan worker report", false, false, false, false, "pre-tool-use", report, "deny", "LADO plan worker"},
	}
	flag := func(on bool) string {
		if on {
			return "1"
		}
		return ""
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(domain.LadoSelfAnalystEnv, flag(tc.analyst))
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

// The analyst's refusal names the report command's form, so a refused
// analyst can retry in it.
func TestLadoSelfAnalystDenyMessageNamesTheReportForm(t *testing.T) {
	if !strings.Contains(ladoSelfAnalystDenyMessage, domain.LadoSelfReportCommandUsage()) {
		t.Fatalf("deny message lacks the report form: %s", ladoSelfAnalystDenyMessage)
	}
}
