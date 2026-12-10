package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// ladoAutomationPayload is a hook payload for one tool call.
func ladoAutomationPayload(t *testing.T, tool string, input map[string]string) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{"tool_name": tool, "tool_input": input})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// setReadOnlyAutomationEnv marks the test's process as a read-only automation
// session with an artifact folder reached through a symbolic link, and
// returns the folder as the environment names it, the worktree and a folder
// outside both.
func setReadOnlyAutomationEnv(t *testing.T) (artifacts, worktree, outside string) {
	t.Helper()
	root := t.TempDir()
	target := filepath.Join(root, "real")
	worktree = filepath.Join(root, "worktree")
	outside = filepath.Join(root, "outside")
	for _, dir := range []string{filepath.Join(target, "artifacts", "charts"), worktree, outside} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// The folder the environment names goes through a link, as a home
	// folder on a linked disk would.
	if err := os.Symlink(target, filepath.Join(root, "linked")); err != nil {
		t.Skipf("symbolic links: %v", err)
	}
	artifacts = filepath.Join(root, "linked", "artifacts")
	// A link inside the folder that points out of it, and a dangling one.
	if err := os.Symlink(worktree, filepath.Join(target, "artifacts", "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "missing.md"), filepath.Join(target, "artifacts", "dangling.md")); err != nil {
		t.Fatal(err)
	}
	t.Setenv(domain.LadoPlanWorkerEnv, "1")
	t.Setenv(domain.LadoReadOnlyAutomationEnv, "1")
	t.Setenv(domain.LadoAutomationArtifactDirEnv, artifacts)
	t.Setenv(domain.LadoAutomationAllowancesEnv, "[]")
	t.Setenv(domain.LadoKnowledgeGardenerEnv, "")
	return artifacts, worktree, outside
}

// A read-only automation writes only inside its artifact folder, also when
// the folder's path goes through a symbolic link, and runs only the fixed
// read-only commands.
func TestLadoReadOnlyAutomationFixedDecision(t *testing.T) {
	artifacts, worktree, outside := setReadOnlyAutomationEnv(t)
	cases := []struct {
		name  string
		tool  string
		input map[string]string
		allow bool
	}{
		{"read", "Read", map[string]string{"file_path": filepath.Join(worktree, "a.go")}, true},
		{"grep", "Grep", map[string]string{"pattern": "x"}, true},
		{"glob", "Glob", map[string]string{"pattern": "*.go"}, true},
		{"ls", "LS", map[string]string{"path": worktree}, true},
		{"todo", "TodoWrite", nil, true},
		{"write artifact", "Write", map[string]string{"file_path": filepath.Join(artifacts, "report.md")}, true},
		{"write artifact subfolder", "Write", map[string]string{"file_path": filepath.Join(artifacts, "charts", "q3.html")}, true},
		{"write artifact new subfolder", "Write", map[string]string{"file_path": filepath.Join(artifacts, "new", "deep", "a.md")}, true},
		{"edit artifact", "Edit", map[string]string{"file_path": filepath.Join(artifacts, "report.md")}, true},
		{"multiedit artifact", "MultiEdit", map[string]string{"file_path": filepath.Join(artifacts, "report.md")}, true},
		{"write artifact real path", "Write", map[string]string{"file_path": filepath.Join(filepath.Dir(filepath.Dir(artifacts)), "real", "artifacts", "r.md")}, false},

		{"write worktree", "Write", map[string]string{"file_path": filepath.Join(worktree, "main.go")}, false},
		{"edit worktree", "Edit", map[string]string{"file_path": filepath.Join(worktree, "main.go")}, false},
		{"multiedit worktree", "MultiEdit", map[string]string{"file_path": filepath.Join(worktree, "main.go")}, false},
		{"write dot-dot escape", "Write", map[string]string{"file_path": artifacts + "/../../worktree/main.go"}, false},
		{"write dot-dot sibling", "Write", map[string]string{"file_path": artifacts + "/../artifacts-evil/a.md"}, false},
		{"write through inner link", "Write", map[string]string{"file_path": filepath.Join(artifacts, "escape", "main.go")}, false},
		{"write dangling link", "Write", map[string]string{"file_path": filepath.Join(artifacts, "dangling.md")}, false},
		{"write relative", "Write", map[string]string{"file_path": "report.md"}, false},
		{"write folder itself", "Write", map[string]string{"file_path": artifacts}, false},
		{"write outside", "Write", map[string]string{"file_path": filepath.Join(outside, "a.md")}, false},
		{"write no path", "Write", map[string]string{}, false},
		{"notebook edit", "NotebookEdit", map[string]string{"notebook_path": filepath.Join(artifacts, "a.ipynb")}, false},
		{"task", "Task", map[string]string{"prompt": "x"}, false},
		{"unknown tool", "mcp__claude-in-chrome__read_page", nil, false},

		{"git log", "Bash", map[string]string{"command": "git log --oneline -20"}, true},
		{"git diff", "Bash", map[string]string{"command": "git diff HEAD~1 -- backend"}, true},
		{"git diff piped", "Bash", map[string]string{"command": "git diff --stat | grep lado | wc -l"}, true},
		{"gh pr view", "Bash", map[string]string{"command": "gh pr view 12 --json title"}, true},
		{"artifact add relative", "Bash", map[string]string{"command": "ao artifact add report.md charts/q3.html"}, true},
		{"artifact add absolute", "Bash", map[string]string{"command": "ao artifact add --json '" + filepath.Join(artifacts, "report.md") + "'"}, true},
		{"report done", "Bash", map[string]string{"command": "ao report --done --note 'daily check finished'"}, true},

		{"git commit", "Bash", map[string]string{"command": "git commit -m wip"}, false},
		{"git push", "Bash", map[string]string{"command": "git push origin HEAD"}, false},
		{"gh pr create", "Bash", map[string]string{"command": "gh pr create --fill"}, false},
		{"echo redirect", "Bash", map[string]string{"command": "echo x > file"}, false},
		{"git log redirect", "Bash", map[string]string{"command": "git log > out.txt"}, false},
		{"git list", "Bash", map[string]string{"command": "git log; rm -rf /"}, false},
		{"git log tee", "Bash", map[string]string{"command": "git log | tee out.txt"}, false},
		{"artifact add worktree", "Bash", map[string]string{"command": "ao artifact add " + filepath.Join(worktree, "main.go")}, false},
		{"artifact add escape", "Bash", map[string]string{"command": "ao artifact add ../../worktree/main.go"}, false},
		{"artifact add none", "Bash", map[string]string{"command": "ao artifact add --json"}, false},
		{"artifact add unknown flag", "Bash", map[string]string{"command": "ao artifact add --title x report.md"}, false},
		{"report piped", "Bash", map[string]string{"command": "ao report --done | head"}, false},
		{"ao spawn", "Bash", map[string]string{"command": "ao spawn --prompt x"}, false},
		{"ao send", "Bash", map[string]string{"command": "ao send --session a --message x"}, false},
		{"knowledge write", "Bash", map[string]string{"command": "ao lado knowledge write --note a <<'EOF'\nx\nEOF"}, false},
		{"plan submit", "Bash", map[string]string{"command": "printf '%s' 'x' | ao lado plan submit --request r"}, false},
		{"cat", "Bash", map[string]string{"command": "cat README.md"}, false},
		{"empty", "Bash", map[string]string{"command": ""}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ladoReadOnlyAutomationToolDecision(ladoAutomationPayload(t, tc.tool, tc.input)); got != tc.allow {
				t.Fatalf("decision = %v, want %v", got, tc.allow)
			}
		})
	}
	if ladoReadOnlyAutomationToolDecision([]byte("{")) {
		t.Fatal("a broken payload was allowed")
	}
}

// Without an artifact folder, or with a relative one, no write passes.
func TestLadoReadOnlyAutomationNeedsAnAbsoluteArtifactFolder(t *testing.T) {
	artifacts, _, _ := setReadOnlyAutomationEnv(t)
	write := ladoAutomationPayload(t, "Write", map[string]string{"file_path": filepath.Join(artifacts, "report.md")})
	add := ladoAutomationPayload(t, "Bash", map[string]string{"command": "ao artifact add report.md"})
	for _, dir := range []string{"", "artifacts", "./artifacts"} {
		t.Setenv(domain.LadoAutomationArtifactDirEnv, dir)
		if ladoReadOnlyAutomationToolDecision(write) || ladoReadOnlyAutomationToolDecision(add) {
			t.Fatalf("artifact folder %q admitted a write", dir)
		}
	}
	t.Setenv(domain.LadoAutomationArtifactDirEnv, "")
	if msg := ladoReadOnlyAutomationDenyMessage(); !strings.Contains(msg, "no artifact folder") {
		t.Fatalf("deny message = %q", msg)
	}
}

// The plan worker's hook answers a read-only automation with the
// automation's decision before the gardener's, and its refusal names the
// fixed rules, the artifact folder and the extra allowances.
func TestAnswerLadoPlanWorkerGivesAutomationsTheirDecision(t *testing.T) {
	artifacts, worktree, _ := setReadOnlyAutomationEnv(t)
	// A gardener mark beside the automation's widens nothing.
	t.Setenv(domain.LadoKnowledgeGardenerEnv, "1")
	answer := func(event string, payload []byte) (bool, map[string]any) {
		t.Helper()
		var out bytes.Buffer
		done, err := answerLadoPlanWorker(&out, event, payload)
		if err != nil {
			t.Fatal(err)
		}
		var res map[string]any
		if err := json.Unmarshal(out.Bytes(), &res); err != nil {
			t.Fatalf("hook output %q: %v", out.String(), err)
		}
		return done, res["hookSpecificOutput"].(map[string]any)
	}

	done, res := answer("pre-tool-use", ladoAutomationPayload(t, "Write", map[string]string{"file_path": filepath.Join(artifacts, "r.md")}))
	if done || res["permissionDecision"] != "allow" {
		t.Fatalf("artifact write: done %v, %v", done, res)
	}
	done, res = answer("pre-tool-use", ladoAutomationPayload(t, "Write", map[string]string{"file_path": filepath.Join(worktree, "a.go")}))
	reason, _ := res["permissionDecisionReason"].(string)
	if done || res["permissionDecision"] != "deny" {
		t.Fatalf("worktree write: done %v, %v", done, res)
	}
	for _, want := range []string{"LADO read-only automation", "Artifact folder: " + artifacts, "no extra commands or tools", "ao report"} {
		if !strings.Contains(reason, want) {
			t.Fatalf("deny reason lacks %q: %s", want, reason)
		}
	}
	// A gardener's knowledge command is not the automation's.
	_, res = answer("pre-tool-use", ladoAutomationPayload(t, "Bash", map[string]string{"command": "ao lado knowledge confirm --note a --base 5"}))
	if res["permissionDecision"] != "deny" {
		t.Fatalf("knowledge confirm: %v", res)
	}
	done, res = answer("permission-request", ladoAutomationPayload(t, "Bash", map[string]string{"command": "git push"}))
	decision, _ := res["decision"].(map[string]any)
	if !done || decision["behavior"] != "deny" || !strings.Contains(decision["message"].(string), "LADO read-only automation") {
		t.Fatalf("permission request: done %v, %v", done, res)
	}
	done, res = answer("permission-request", ladoAutomationPayload(t, "Bash", map[string]string{"command": "git log -1"}))
	if decision, _ := res["decision"].(map[string]any); !done || decision["behavior"] != "allow" {
		t.Fatalf("permission request git log: done %v, %v", done, res)
	}

	// Without the automation mark the gardener's decision applies again.
	t.Setenv(domain.LadoReadOnlyAutomationEnv, "")
	_, res = answer("pre-tool-use", ladoAutomationPayload(t, "Bash", map[string]string{"command": "ao lado knowledge confirm --note a --base 5"}))
	if res["permissionDecision"] != "allow" {
		t.Fatalf("gardener knowledge confirm: %v", res)
	}
}
