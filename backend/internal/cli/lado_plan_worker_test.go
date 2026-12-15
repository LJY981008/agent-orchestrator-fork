package cli

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// A plan worker runs in the rules' ceiling, bypass-permissions included
// (#171). Claude Code then sends no PermissionRequest, but PreToolUse still
// runs, and the plan worker's hook denies there: a write, a commit and a pull
// request stay refused while reading is allowed.
func TestHooksKeepAPlanWorkerReadOnlyInBypassMode(t *testing.T) {
	for _, tc := range []struct {
		name  string
		tool  string
		input map[string]any
		want  string
	}{
		{"write", "Write", map[string]any{"file_path": "a.go", "content": "x"}, "deny"},
		{"edit", "Edit", map[string]any{"file_path": "a.go"}, "deny"},
		{"commit", "Bash", map[string]any{"command": "git commit -am change"}, "deny"},
		{"pull request", "Bash", map[string]any{"command": "gh pr create --title x --body y"}, "deny"},
		{"merge request", "Bash", map[string]any{"command": "glab mr create --title x"}, "deny"},
		{"push", "Bash", map[string]any{"command": "git push origin HEAD:refs/heads/x"}, "deny"},
		{"read", "Read", map[string]any{"file_path": "a.go"}, "allow"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AO_SESSION_ID", "demo-plan-1")
			t.Setenv("AO_REVIEW_SESSION_ID", "")
			t.Setenv(domain.LadoPlanWorkerEnv, "1")
			cfg := setConfigEnv(t)
			srv, _ := activityServer(t, http.StatusOK, `{"ok":true}`)
			writeRunFileFor(t, cfg, srv)
			payload, _ := json.Marshal(map[string]any{"tool_name": tc.tool, "tool_input": tc.input, "permission_mode": "bypassPermissions"})
			out, errOut, err := executeCLI(t, Deps{In: strings.NewReader(string(payload)), ProcessAlive: func(int) bool { return true }}, "hooks", "claude-code", "pre-tool-use")
			if err != nil {
				t.Fatalf("hooks: %v\nstderr=%s", err, errOut)
			}
			res := decodeHookDecision(t, out)
			if res.HookSpecificOutput.HookEventName != "PreToolUse" || res.HookSpecificOutput.PermissionDecision != tc.want || res.HookSpecificOutput.Reason == "" {
				t.Fatalf("decision %+v, want %s with a reason", res.HookSpecificOutput, tc.want)
			}
		})
	}
}
