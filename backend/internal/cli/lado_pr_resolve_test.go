package cli

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/caller"
)

// ladoResolveServer answers resolve-comments with status and body and
// records the caller header of each request.
func ladoResolveServer(t *testing.T, status int, body string) (*httptest.Server, *[]string) {
	t.Helper()
	var callers []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/prs/42/resolve-comments" {
			callers = append(callers, r.Header.Get(caller.Header))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv, &callers
}

// TestLadoPRResolveCommentsNamesTheCallingSession: the daemon narrows a
// number open in more than one repository by the calling session (#175), so
// a worker's resolve-comments carries its session, and a command typed in
// its terminal tab does not.
func TestLadoPRResolveCommentsNamesTheCallingSession(t *testing.T) {
	for _, tc := range []struct {
		name, shell, want string
	}{
		{name: "agent", want: "w-1"},
		{name: "shell tab", shell: "1", want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := setConfigEnv(t)
			t.Setenv("AO_SESSION_ID", "w-1")
			t.Setenv(caller.ShellTerminalEnv, tc.shell)
			srv, callers := ladoResolveServer(t, http.StatusOK, `{"ok":true,"resolved":1}`)
			writeRunFileFor(t, cfg, srv)

			if _, errOut, err := executeCLI(t, aliveDeps(), "pr", "resolve-comments", "42", "PRRT_x"); err != nil {
				t.Fatalf("unexpected error: %v\nstderr=%s", err, errOut)
			}
			if len(*callers) != 1 || (*callers)[0] != tc.want {
				t.Fatalf("caller headers = %q, want [%q]", *callers, tc.want)
			}
		})
	}
}

// TestLadoPRResolveCommentsShowsTheRepositories: when the daemon cannot tell
// which repository's PR the number means, the command's error is its message
// with the overlapping repositories.
func TestLadoPRResolveCommentsShowsTheRepositories(t *testing.T) {
	cfg := setConfigEnv(t)
	message := "pull request number 42 is open in more than one repository (github.com/acme/widgets, gitlab.example.com/group/app); run the command from the session that owns the pull request, or pass a review thread id from it"
	srv, _ := ladoResolveServer(t, http.StatusUnprocessableEntity,
		`{"error":"unprocessable","code":"PR_PRECONDITIONS_UNMET","message":"`+message+`","details":{"repositories":["github.com/acme/widgets","gitlab.example.com/group/app"]}}`)
	writeRunFileFor(t, cfg, srv)

	_, errOut, err := executeCLI(t, aliveDeps(), "pr", "resolve-comments", "42", "PRRT_x")
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error()+errOut, message) {
		t.Fatalf("error = %v stderr = %q, want %q", err, errOut, message)
	}
}
