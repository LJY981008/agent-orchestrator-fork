package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// issueGuardGit gives each folder the origin remote the map names.
type issueGuardGit map[string]string

func (issueGuardGit) CurrentBranch(string) string { return "" }
func (f issueGuardGit) Config(dir string) map[string][]string {
	remote, ok := f[dir]
	if !ok {
		return nil
	}
	return map[string][]string{"remote.origin.url": {remote}}
}
func (issueGuardGit) RemoteHead(string, string) string { return "" }

func issueGH(repo string, number int, action string) ladoIssueWrite {
	return ladoIssueWrite{Provider: ladoIssueProviderGitHub, Repo: repo, Number: number, Action: action}
}

func issueGL(repo string, number int, action string) ladoIssueWrite {
	return ladoIssueWrite{Provider: ladoIssueProviderGitLab, Repo: repo, Number: number, Action: action}
}

// The guard finds each issue write a command makes, with the repository the
// command names or the folder's origin remote, and nothing else.
func TestLadoIssueGuardFindsIssueWrites(t *testing.T) {
	git := issueGuardGit{
		"/repo":  "git@github.com:o/r.git",
		"/other": "https://github.com/a/b",
		"/gl":    "ssh://git@gitlab.example.com:2222/grp/sub/proj.git",
	}
	const c, e = ladoIssueActionComment, ladoIssueActionEdit
	cases := []struct {
		command string
		cwd     string
		want    []ladoIssueWrite
	}{
		{"gh issue comment 134 -b x", "/repo", []ladoIssueWrite{issueGH("o/r", 134, c)}},
		{"gh issue comment '#134' --body=x", "/repo", []ladoIssueWrite{issueGH("o/r", 134, c)}},
		{"gh issue comment https://github.com/X/Y/issues/9 -b x", "/repo", []ladoIssueWrite{issueGH("X/Y", 9, c)}},
		{"gh issue comment 134 -R O/R -b x", "/repo", []ladoIssueWrite{issueGH("O/R", 134, c)}},
		{"gh issue comment 134 --repo github.com/O/R -b x", "/repo", []ladoIssueWrite{issueGH("O/R", 134, c)}},
		{"GH_REPO=a/b gh issue comment 1 -b x", "/repo", []ladoIssueWrite{issueGH("a/b", 1, c)}},
		{"gh issue edit 134 --body x", "/repo", []ladoIssueWrite{issueGH("o/r", 134, e)}},
		{"gh issue edit 134 -t x", "/repo", []ladoIssueWrite{issueGH("o/r", 134, e)}},
		{"gh issue edit 134 --title=x --add-label y", "/repo", []ladoIssueWrite{issueGH("o/r", 134, e)}},
		{"gh issue edit 3 4 -F body.md", "/repo", []ladoIssueWrite{issueGH("o/r", 3, e), issueGH("o/r", 4, e)}},
		{"gh issue close 134 -c done", "/repo", []ladoIssueWrite{issueGH("o/r", 134, c)}},
		{"gh issue reopen 134 --comment again", "/repo", []ladoIssueWrite{issueGH("o/r", 134, c)}},
		{"gh api -X POST repos/o/r/issues/134/comments -f body=x", "/repo", []ladoIssueWrite{issueGH("o/r", 134, c)}},
		{"gh api repos/O/R/issues/134/comments -f body=x", "/repo", []ladoIssueWrite{issueGH("O/R", 134, c)}},
		{"gh api /repos/{owner}/{repo}/issues/134/comments --input b.json", "/repo", []ladoIssueWrite{issueGH("o/r", 134, c)}},
		{"gh api --method PATCH repos/o/r/issues/134 -f body=x", "/repo", []ladoIssueWrite{issueGH("o/r", 134, e)}},
		{"gh api -XPATCH https://api.github.com/repos/o/r/issues/5 -f title=x", "/repo", []ladoIssueWrite{issueGH("o/r", 5, e)}},
		{"glab issue note 7 -m x", "/gl", []ladoIssueWrite{issueGL("grp/sub/proj", 7, c)}},
		{"glab issue note create 7 -m x", "/gl", []ladoIssueWrite{issueGL("grp/sub/proj", 7, c)}},
		{"glab issue comment 7 -m x -R g/p", "/gl", []ladoIssueWrite{issueGL("g/p", 7, c)}},
		{"glab issue note https://gitlab.example.com/g/s/p/-/issues/8 -m x", "/gl", []ladoIssueWrite{issueGL("g/s/p", 8, c)}},
		{"glab issue update 7 --description x", "/gl", []ladoIssueWrite{issueGL("grp/sub/proj", 7, e)}},
		{"glab issue update 7 -t x -l bug", "/gl", []ladoIssueWrite{issueGL("grp/sub/proj", 7, e)}},
		{"glab api -X POST projects/g%2Fp/issues/7/notes -f body=x", "/gl", []ladoIssueWrite{issueGL("g/p", 7, c)}},
		{"glab api projects/:id/issues/7/notes -f body=x", "/gl", []ladoIssueWrite{issueGL("grp/sub/proj", 7, c)}},
		{"glab api -X PUT projects/42/issues/7 -f title=x", "/gl", []ladoIssueWrite{issueGL("", 7, e)}},
		{`bash -c "gh issue comment 134 -b x"`, "/repo", []ladoIssueWrite{issueGH("o/r", 134, c)}},
		{"eval gh issue comment 134 -b x", "/repo", []ladoIssueWrite{issueGH("o/r", 134, c)}},
		{"echo $(gh issue comment 134 -b x)", "/repo", []ladoIssueWrite{issueGH("o/r", 134, c)}},
		{"cd /other && gh issue comment 5 -b x", "/repo", []ladoIssueWrite{issueGH("a/b", 5, c)}},
		{"gh issue comment 5 -b x; gh issue comment 5 -b y", "/repo", []ladoIssueWrite{issueGH("o/r", 5, c)}},
		// No -R and no origin remote: the number alone.
		{"gh issue comment 134 -b x", "/none", []ladoIssueWrite{issueGH("", 134, c)}},

		// Nothing the issue snapshot holds changes.
		{"gh issue edit 134 --add-label x", "/repo", nil},
		{"gh issue edit 134 -m v1 --add-assignee @me", "/repo", nil},
		{"gh issue view 134", "/repo", nil},
		{"gh issue close 134", "/repo", nil},
		{"gh issue create -t x -b y", "/repo", nil},
		{"gh pr comment 5 -b x", "/repo", nil},
		{"gh api repos/o/r/issues/134/comments", "/repo", nil},
		{"gh api repos/o/r/issues/134", "/repo", nil},
		{"gh api -X PATCH repos/o/r/issues/comments/99 -f body=x", "/repo", nil},
		{"gh api repos/o/r/issues/134 -f title=x", "/repo", nil},
		{"glab issue update 7 --label x", "/gl", nil},
		{"glab issue view 7", "/gl", nil},
		{"glab api projects/g%2Fp/issues/7/notes", "/gl", nil},
		{`echo "gh issue comment 1 -b x"`, "/repo", nil},
		{"go test ./...", "/repo", nil},
	}
	for _, tc := range cases {
		t.Run(tc.command, func(t *testing.T) {
			got, why := newLadoIssueGuard(git).scan(tc.command, tc.cwd)
			if why != "" {
				t.Fatalf("unreadable: %s", why)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("writes = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// A command the guard cannot read is refused only when it may write an issue.
func TestLadoIssueGuardRefusesAnUnreadableIssueWrite(t *testing.T) {
	if _, why := newLadoIssueGuard(issueGuardGit{}).scan(`gh issue comment 134 -b "x`, "/repo"); !strings.Contains(why, "one plain command") {
		t.Fatalf("why = %q", why)
	}
	if writes, why := newLadoIssueGuard(issueGuardGit{}).scan(`echo "x`, "/repo"); why != "" || writes != nil {
		t.Fatalf("an unreadable command that writes no issue: %+v %q", writes, why)
	}
}

func TestLadoIssueGuardReadsRemoteURLs(t *testing.T) {
	for remote, want := range map[string]string{
		"git@github.com:o/r.git":                             "o/r",
		"https://github.com/o/r":                             "o/r",
		"https://github.com/o/r.git/":                        "o/r",
		"ssh://git@gitlab.example.com:2222/grp/sub/proj.git": "grp/sub/proj",
		"/srv/git/r.git":                                     "",
		"../r":                                               "",
		"C:/repos/r":                                         "",
		"":                                                   "",
	} {
		if got := ladoRemoteRepo(remote); got != want {
			t.Errorf("ladoRemoteRepo(%q) = %q, want %q", remote, got, want)
		}
	}
}

// issueCheckDaemon answers issue write checks with answer and records them;
// it answers activity reports with ok.
type issueCheckDaemon struct {
	mu       sync.Mutex
	requests []ladoIssueWriteCheckRequest
}

func (d *issueCheckDaemon) checks() []ladoIssueWriteCheckRequest {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]ladoIssueWriteCheckRequest(nil), d.requests...)
}

func newIssueCheckDaemon(t *testing.T, status int, answer string) (*httptest.Server, *issueCheckDaemon) {
	t.Helper()
	d := &issueCheckDaemon{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/lado/issue-write-checks":
			body, _ := io.ReadAll(r.Body)
			var req ladoIssueWriteCheckRequest
			if err := json.Unmarshal(body, &req); err != nil {
				t.Errorf("check body %s: %v", body, err)
			}
			d.mu.Lock()
			d.requests = append(d.requests, req)
			d.mu.Unlock()
			w.WriteHeader(status)
			_, _ = io.WriteString(w, answer)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/activity"):
			_, _ = io.WriteString(w, `{"ok":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, d
}

const ladoIssueBlockedAnswer = `{"blocked":true,"taskId":"lado-task-1","issue":"o/r#134","revision":2,` +
	`"message":"LADO: o/r#134 has plan revision 2; use POST /api/v1/lado/tasks/lado-task-1/plan-requests with a note"}`

// issueGuardHook runs AO's Claude Code hook for a Bash command of a session
// that is a LADO orchestrator when orchestrator is true.
func issueGuardHook(t *testing.T, srv *httptest.Server, event, command, cwd string, orchestrator bool) (string, string) {
	t.Helper()
	t.Setenv("AO_SESSION_ID", "demo-orchestrator-1")
	t.Setenv("AO_REVIEW_SESSION_ID", "")
	t.Setenv(domain.LadoPlanWorkerEnv, "")
	t.Setenv(domain.LadoWorkerEnv, "")
	value := ""
	if orchestrator {
		value = "1"
	}
	t.Setenv(domain.LadoOrchestratorEnv, value)
	cfg := setConfigEnv(t)
	writeRunFileFor(t, cfg, srv)
	payload, _ := json.Marshal(map[string]any{"tool_name": "Bash", "cwd": cwd, "tool_input": map[string]any{"command": command}})
	out, errOut, err := executeCLI(t, Deps{In: strings.NewReader(string(payload)), ProcessAlive: func(int) bool { return true }}, "hooks", "claude-code", event)
	if err != nil {
		t.Fatalf("hooks: %v\nstderr=%s", err, errOut)
	}
	return out, errOut
}

// When the daemon says the issue is protected, a LADO orchestrator's issue
// writes are denied with the daemon's message.
func TestLadoIssueGuardDeniesWhenTheDaemonBlocks(t *testing.T) {
	cwd := t.TempDir()
	for _, command := range []string{
		"gh issue comment 134 -b x",
		"gh issue edit 134 --body x",
		"glab issue note 7 -m x",
		"gh api -X POST repos/o/r/issues/134/comments -f body=x",
	} {
		t.Run(command, func(t *testing.T) {
			srv, daemon := newIssueCheckDaemon(t, http.StatusOK, ladoIssueBlockedAnswer)
			out, _ := issueGuardHook(t, srv, "pre-tool-use", command, cwd, true)
			res := decodeHookDecision(t, out)
			if res.HookSpecificOutput.HookEventName != "PreToolUse" || res.HookSpecificOutput.PermissionDecision != "deny" ||
				!strings.Contains(res.HookSpecificOutput.Reason, "plan-requests") {
				t.Fatalf("decision %+v", res.HookSpecificOutput)
			}
			if checks := daemon.checks(); len(checks) != 1 || checks[0].SessionID != "demo-orchestrator-1" {
				t.Fatalf("checks = %+v", checks)
			}
		})
	}
	srv, daemon := newIssueCheckDaemon(t, http.StatusOK, ladoIssueBlockedAnswer)
	issueGuardHook(t, srv, "pre-tool-use", "gh api -X POST repos/o/r/issues/134/comments -f body=x", cwd, true)
	want := ladoIssueWriteCheckRequest{SessionID: "demo-orchestrator-1", Provider: "github", Repo: "o/r", Number: 134, Action: "comment"}
	if checks := daemon.checks(); len(checks) != 1 || checks[0] != want {
		t.Fatalf("checks = %+v, want %+v", checks, want)
	}
}

// A permission prompt for a protected issue write is denied with the message.
func TestLadoIssueGuardDeniesThePermissionPrompt(t *testing.T) {
	srv, _ := newIssueCheckDaemon(t, http.StatusOK, ladoIssueBlockedAnswer)
	out, _ := issueGuardHook(t, srv, "permission-request", "gh issue comment 134 -b x", t.TempDir(), true)
	res := decodeHookDecision(t, out)
	if res.HookSpecificOutput.HookEventName != "PermissionRequest" || res.HookSpecificOutput.Decision.Behavior != "deny" ||
		!strings.Contains(res.HookSpecificOutput.Decision.Message, "lado-task-1") {
		t.Fatalf("decision %+v", res.HookSpecificOutput)
	}
}

// An issue the daemon allows passes; a command that writes no issue passes
// without asking the daemon.
func TestLadoIssueGuardAllows(t *testing.T) {
	cwd := t.TempDir()
	srv, daemon := newIssueCheckDaemon(t, http.StatusOK, `{"blocked":false}`)
	if out, _ := issueGuardHook(t, srv, "pre-tool-use", "gh issue comment 134 -b x", cwd, true); strings.TrimSpace(out) != "" {
		t.Fatalf("an allowed write got %q", out)
	}
	if checks := daemon.checks(); len(checks) != 1 {
		t.Fatalf("checks = %+v, want one", checks)
	}
	for _, command := range []string{"gh issue edit 134 --add-label x", "gh issue view 134", "gh api repos/o/r/issues/134/comments"} {
		srv, daemon := newIssueCheckDaemon(t, http.StatusOK, ladoIssueBlockedAnswer)
		if out, _ := issueGuardHook(t, srv, "pre-tool-use", command, cwd, true); strings.TrimSpace(out) != "" {
			t.Errorf("%q: output %q, want none", command, out)
		}
		if checks := daemon.checks(); len(checks) != 0 {
			t.Errorf("%q asked the daemon: %+v", command, checks)
		}
	}
}

// A daemon that fails lets the write through and leaves the failure in the
// hook log.
func TestLadoIssueGuardFailsOpenWhenTheDaemonFails(t *testing.T) {
	srv, daemon := newIssueCheckDaemon(t, http.StatusInternalServerError, `{"error":{"code":"BOOM","message":"boom"}}`)
	out, errOut := issueGuardHook(t, srv, "pre-tool-use", "gh issue comment 134 -b x", t.TempDir(), true)
	if strings.TrimSpace(out) != "" {
		t.Fatalf("output %q, want none", out)
	}
	if len(daemon.checks()) != 1 || !strings.Contains(errOut, "lado issue write check") {
		t.Fatalf("checks %+v, stderr %q", daemon.checks(), errOut)
	}
}

// A session without the LADO orchestrator mark (no LADO project) gets no
// output and never asks the daemon; neither does a LADO execution worker.
func TestLadoIssueGuardIgnoresOtherSessions(t *testing.T) {
	srv, daemon := newIssueCheckDaemon(t, http.StatusOK, ladoIssueBlockedAnswer)
	if out, _ := issueGuardHook(t, srv, "pre-tool-use", "gh issue comment 134 -b x", t.TempDir(), false); strings.TrimSpace(out) != "" {
		t.Fatalf("output %q, want none", out)
	}
	if checks := daemon.checks(); len(checks) != 0 {
		t.Fatalf("asked the daemon: %+v", checks)
	}
	t.Setenv(domain.LadoWorkerEnv, "1")
	t.Setenv(domain.LadoOrchestratorEnv, "1")
	if ladoOrchestratorSession() {
		t.Fatal("an execution worker counts as an orchestrator")
	}
}

// An unreadable command that may write an issue is refused without the
// daemon.
func TestLadoIssueGuardDeniesAnUnreadableCommand(t *testing.T) {
	srv, daemon := newIssueCheckDaemon(t, http.StatusOK, `{"blocked":false}`)
	out, _ := issueGuardHook(t, srv, "pre-tool-use", `gh issue comment 134 -b "x`, t.TempDir(), true)
	res := decodeHookDecision(t, out)
	if res.HookSpecificOutput.PermissionDecision != "deny" || !strings.Contains(res.HookSpecificOutput.Reason, "one plain command") {
		t.Fatalf("decision %+v", res.HookSpecificOutput)
	}
	if checks := daemon.checks(); len(checks) != 0 {
		t.Fatalf("asked the daemon: %+v", checks)
	}
}

// Without -R the repository comes from the origin remote of the folder the
// command runs in; a folder without one sends the number alone.
func TestLadoIssueGuardReadsTheRepositoryFromTheFolder(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "git@github.com:LJY/fork.git"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	srv, daemon := newIssueCheckDaemon(t, http.StatusOK, `{"blocked":false}`)
	issueGuardHook(t, srv, "pre-tool-use", "gh issue comment 134 -b x", repo, true)
	issueGuardHook(t, srv, "pre-tool-use", "gh issue comment 135 -b x", t.TempDir(), true)
	checks := daemon.checks()
	if len(checks) != 2 || checks[0].Repo != "LJY/fork" || checks[0].Number != 134 || checks[1].Repo != "" || checks[1].Number != 135 {
		t.Fatalf("checks = %+v", checks)
	}
}

// #278: the plain refusal, given when the daemon sends no message, points to
// the shared record places and never to the project memo as a place to write.
func TestLadoIssueWriteDenyReasonUsesTheRecordPlaces(t *testing.T) {
	reason := ladoIssueWriteDenyReason(ladoIssueWrite{Repo: "o/r", Number: 134}, ladoIssueWriteCheckResponse{Blocked: true})
	if !strings.HasSuffix(reason, domain.LadoIssueWriteAlternative()) || strings.Contains(reason, "project memo or a LADO knowledge note") {
		t.Fatalf("reason = %q", reason)
	}
}
