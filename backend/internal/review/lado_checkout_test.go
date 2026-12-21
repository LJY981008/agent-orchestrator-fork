package review

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/claudecode"
	claudereview "github.com/aoagents/agent-orchestrator/backend/internal/adapters/reviewer/claudecode"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// ladoCheckoutFixture is a workspace worker with one child repository whose
// remote is a self-managed GitLab over a custom SSH port, and the merge request
// open from it.
func ladoCheckoutFixture(t *testing.T, remote string) (domain.SessionRecord, *fixtureReviewProject, domain.PullRequest, func(...string) string) {
	t.Helper()
	root := t.TempDir()
	child := filepath.Join(root, "svc-api")
	if err := os.MkdirAll(child, 0o700); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid"}, args...)...)
		cmd.Dir = child
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "main")
	git("commit", "--allow-empty", "-qm", "fixture")
	git("remote", "add", "origin", remote)

	worker := liveWorker()
	worker.Metadata.WorkspacePath = root
	catalog := &fixtureReviewProject{
		project: domain.ProjectRecord{ID: "mer", Kind: domain.ProjectKindWorkspace},
		repos:   []domain.WorkspaceRepoRecord{{Name: "svc-api", RelativePath: "svc-api", RepoOriginURL: remote}},
		trees:   []domain.SessionWorktreeRecord{{SessionID: worker.ID, RepoName: "svc-api", WorktreePath: child}},
	}
	mr := domain.PullRequest{
		URL: testGitLabMR1, HTMLURL: testGitLabMR1, Number: 1, HeadSHA: git("rev-parse", "HEAD"),
		Provider: "gitlab", Host: "gitlab.example.com", Repo: "a/b/c",
	}
	return worker, catalog, mr, git
}

// A Claude Code reviewer that starts in the child repository's checkout of a
// workspace keeps everything LADO adds to a reviewer: the environment values,
// the developer's section, the GitLab instructions and the read-only submit
// policy. Starting it leaves the checkout clean, so LADO can still verify it.
func TestWorkspaceCheckoutKeepsLadosReviewerHooks(t *testing.T) {
	t.Cleanup(func() { SetLadoReviewerEnv(nil); SetLadoSystemSection(nil) })
	SetLadoReviewerEnv(func(context.Context, domain.ProjectID, domain.AgentHarness) (map[string]string, error) {
		return map[string]string{domain.LadoClaudeCompactWindowEnv: "200000"}, nil
	})
	const section = "## User instructions (managed by LADO)"
	SetLadoSystemSection(func(context.Context, domain.SessionID, domain.AgentHarness) (string, error) { return section, nil })

	name := "claude"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())

	worker, catalog, mr, git := ladoCheckoutFixture(t, "ssh://git@gitlab.example.com:30022/a/b/c.git")
	rt, dataDir := &fakeRuntime{}, t.TempDir()
	checkout := NewLauncher(fakeReviewerResolver{reviewer: claudereview.New(), ok: true}, rt, dataDir)
	launcher := &fakeLauncher{handle: "review-mer-1"}
	launcher.onSpawn = func(spec LaunchSpec) {
		spec.InterfaceMode = domain.ReviewerInterfaceTUI
		if _, err := checkout.Spawn(context.Background(), spec); err != nil {
			t.Fatal(err)
		}
	}
	eng := newEngineForTest(&fakeStore{}, fakeSessions{rec: worker, ok: true}, fakePRs{prs: []domain.PullRequest{mr}}, catalog, launcher)
	if _, err := eng.TriggerWithOptions(context.Background(), worker.ID, TriggerOptions{Harness: domain.ReviewerClaudeCode, PRURL: mr.URL}); err != nil {
		t.Fatalf("Trigger: %v", err)
	}

	cfg := rt.createCfg
	if want := filepath.Join(worker.Metadata.WorkspacePath, "svc-api"); cfg.WorkspacePath != want {
		t.Fatalf("the reviewer starts in %q, want the child checkout %q", cfg.WorkspacePath, want)
	}
	for key, want := range map[string]string{
		domain.LadoClaudeCompactWindowEnv: "200000",
		domain.LadoClaudeAccountDialogEnv: "1",
		"AO_REVIEW_WORKER_SESSION_ID":     string(worker.ID),
	} {
		if cfg.Env[key] != want {
			t.Errorf("reviewer env %s = %q, want %q", key, cfg.Env[key], want)
		}
	}
	system, task := "", ""
	if err := filepath.WalkDir(filepath.Join(dataDir, "prompts"), func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if filepath.Base(path) == "system.md" {
			system = string(data)
		} else if strings.Contains(string(data), testGitLabMR1) {
			task = string(data)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(system, section+"\n") || !strings.Contains(system, "do not post on GitLab yourself") {
		t.Fatalf("system prompt lacks LADO's section or GitLab's posting rule:\n%s", system)
	}
	submit := ""
	for _, line := range strings.Split(task, "\n") {
		if strings.Contains(line, "| ao review submit") {
			submit = strings.NewReplacer("<run-id>", "run-1", "<approved|changes_requested>", "approved", "<your full review markdown>", "Ready.",
				"<file>", "a.go", "<n>", "1", "<finding>", "None").Replace(strings.TrimLeft(line, " "))
		}
	}
	if strings.Contains(task, "gh api") || !strings.Contains(task, "do not run git fetch") || !claudecode.ReviewerSubmitCommandAllowed(submit, string(worker.ID)) {
		t.Fatalf("review task is not the read-only GitLab one (submit %q):\n%s", submit, task)
	}
	args := strings.Join(cfg.Argv, "\n")
	for _, tool := range claudecode.ReviewerDisallowedTools {
		if !strings.Contains(args, tool) {
			t.Errorf("the reviewer starts without refusing %q: %q", tool, cfg.Argv)
		}
	}
	if !slices.Contains(cfg.Argv, "--permission-mode") && !strings.Contains(args, `"defaultMode":"default"`) {
		t.Errorf("the reviewer does not start in the default permission mode: %q", cfg.Argv)
	}
	if status := git("status", "--porcelain", "--untracked-files=all"); status != "" {
		t.Errorf("starting the reviewer changed the checkout:\n%s", status)
	}
}

// The registered remote and the checkout's may be written differently (https
// here, ssh with a port there) and still name the merge request's repository;
// another host never does.
func TestWorkspaceCheckoutAcceptsAnSSHPort(t *testing.T) {
	const ssh, https = "ssh://git@gitlab.example.com:30022/a/b/c.git", "https://gitlab.example.com/a/b/c.git"
	for _, tc := range []struct {
		name, registered, remote string
		ok                       bool
	}{
		{"ssh port both", ssh, ssh, true},
		{"registered https", https, ssh, true},
		{"checkout https", ssh, https, true},
		{"other host registered", "ssh://git@other.example.com:30022/a/b/c.git", ssh, false},
		{"checkout moved to another host", ssh, "ssh://git@other.example.com:30022/a/b/c.git", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			worker, catalog, mr, _ := ladoCheckoutFixture(t, tc.remote)
			catalog.repos[0].RepoOriginURL = tc.registered
			path, err := reviewCheckout(context.Background(), catalog.project, worker, catalog.repos, catalog.trees, mr, mr.HeadSHA)
			if (err == nil) != tc.ok || (tc.ok && path != catalog.trees[0].WorktreePath) {
				t.Fatalf("checkout = %q, %v; want ok=%v", path, err, tc.ok)
			}
		})
	}
}
