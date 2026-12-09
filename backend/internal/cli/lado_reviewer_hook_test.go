package cli

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// LADO fork (#142): the terminal reviewer's PermissionRequest hook answers the
// GitLab review batch shapes hooks_test.go does not cover. A mixed queue
// (GitHub and GitLab runs in one batch) records both entries through one
// stdin batch; a batch read from a file stays denied.
func TestLadoReviewerHookGitLabBatch(t *testing.T) {
	const mixedJSON = `'{ \"reviews\": [ ` +
		`{ \"runId\": \"run-gh\", \"verdict\": \"approved\", \"body\": \"ok\", \"githubReviewId\": \"101\" }, ` +
		`{ \"runId\": \"run-gl\", \"verdict\": \"changes_requested\", \"body\": \"the worker'\\''s check\", ` +
		`\"comments\": [ { \"path\": \"a.go\", \"line\": 3, \"body\": \"fix\" } ] } ] }'`
	cases := []struct {
		name    string
		payload string
		want    string
	}{
		{"mixed queue batch", `{"tool_name":"Bash","tool_input":{"command":"printf '%s' ` + mixedJSON + ` | ao review submit --session worker-7 --reviews -"}}`, "allow"},
		{"batch from a file", `{"tool_name":"Bash","tool_input":{"command":"ao review submit --session worker-7 --reviews /tmp/r.json"}}`, "deny"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AO_REVIEW_SESSION_ID", "review-7")
			t.Setenv("AO_REVIEW_WORKER_SESSION_ID", "worker-7")
			t.Setenv("AO_REVIEW_HARNESS", "claude-code")
			cfg := setConfigEnv(t)
			srv, capture := activityServer(t, http.StatusOK, `{"ok":true}`)
			writeRunFileFor(t, cfg, srv)

			out, errOut, err := executeCLI(t, Deps{
				In:           strings.NewReader(tc.payload),
				ProcessAlive: func(int) bool { return true },
			}, "hooks", "claude-code", "permission-request")
			if err != nil {
				t.Fatalf("unexpected error: %v\nstderr=%s", err, errOut)
			}
			if capture.hits != 0 {
				t.Fatalf("reviewer permission-request reported activity; body=%s", capture.body)
			}
			var res claudePermissionHookOutput
			if err := json.Unmarshal([]byte(out), &res); err != nil {
				t.Fatalf("decode hook output: %v\nout=%s", err, out)
			}
			if got := res.HookSpecificOutput.Decision.Behavior; got != tc.want {
				t.Fatalf("behavior = %q, want %q\nout=%s", got, tc.want, out)
			}
		})
	}
}
