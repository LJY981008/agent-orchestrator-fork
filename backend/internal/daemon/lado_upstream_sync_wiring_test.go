package daemon

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoupstream"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// ladoUpstreamGit runs git in dir for the upstream sync wiring test.
func ladoUpstreamGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// ladoUpstreamRepos makes an upstream and a fork, both bare and sharing a
// first commit, and the project: a clone of the fork with the upstream as
// the remote "upstream". The upstream then gets newCommits commits.
func ladoUpstreamRepos(t *testing.T, newCommits int) (project, upstream string) {
	t.Helper()
	root := t.TempDir()
	global := filepath.Join(root, "gitconfig")
	if err := os.WriteFile(global, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "LADO Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "lado@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "LADO Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "lado@example.com")
	work := filepath.Join(root, "work")
	ladoUpstreamGit(t, root, "init", "-q", "-b", "main", work)
	commit := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(work, name), []byte(name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		ladoUpstreamGit(t, work, "add", ".")
		ladoUpstreamGit(t, work, "commit", "-q", "-m", "feat: "+name)
	}
	commit("seed")
	upstream, fork := filepath.Join(root, "up.git"), filepath.Join(root, "fork.git")
	for _, bare := range []string{upstream, fork} {
		ladoUpstreamGit(t, root, "init", "-q", "--bare", "-b", "main", bare)
		ladoUpstreamGit(t, work, "push", "-q", bare, "main")
	}
	for i := range newCommits {
		commit("up-" + string(rune('a'+i)))
	}
	ladoUpstreamGit(t, work, "push", "-q", upstream, "main")
	project = filepath.Join(root, "project")
	ladoUpstreamGit(t, root, "clone", "-q", fork, project)
	ladoUpstreamGit(t, project, "remote", "add", "upstream", upstream)
	return project, upstream
}

// TestWireLadoUpstreamSyncServesTheAPIAndStops: the wired upstream sync,
// over the real store and task service, answers the defaults, refuses the
// fork's own remote by its field, pins the upstream's URL, checks at once
// under the threshold with one orchestrator notice, and its loop ends with
// the daemon's context (#136).
func TestWireLadoUpstreamSyncServesTheAPIAndStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	useLadoStoredTokens(t, nil)
	project, upstream := ladoUpstreamRepos(t, 3)
	cfg := config.Config{DataDir: t.TempDir(), StateDir: t.TempDir()}
	store := sqlitetest.MustOpen(t)
	at := time.Now().UTC().Truncate(time.Second)
	if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: "mer", Path: project, RegisteredAt: at}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if _, err := store.SetLadoMode(ctx, "mer", true, at); err != nil {
		t.Fatalf("SetLadoMode: %v", err)
	}
	log := slog.New(slog.DiscardHandler)
	work := wireLadoWork(ctx, cfg, store, &recordingProjectCloner{}, ladoWorkDeps{}, log)
	sync := wireLadoUpstreamSync(cfg, store, work.tasks, log)
	api := httptest.NewServer(httpd.NewRouterWithControl(config.Config{}, log, nil, httpd.APIDeps{LadoUpstreamSync: sync}, httpd.ControlDeps{}))
	t.Cleanup(api.Close)
	sync.Start(ctx)

	call := func(method, path, body string, want int) map[string]any {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, api.URL+"/api/v1/lado/projects/mer/upstream-sync"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s upstream-sync%s: %v", method, path, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("%s upstream-sync%s = %d %s, want %d", method, path, resp.StatusCode, raw, want)
		}
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode %s: %v", raw, err)
		}
		return out
	}

	view := call(http.MethodGet, "", "", http.StatusOK)
	if view["remote"] != "" || view["branch"] != domain.LadoUpstreamDefaultBranch || view["intervalDays"] != float64(domain.LadoUpstreamDefaultIntervalDays) {
		t.Fatalf("default view = %v", view)
	}

	refused := call(http.MethodPut, "", `{"remote":"origin","branch":"main","checkEnabled":false,"intervalDays":7,"commitThreshold":200,"overlapThreshold":0}`, http.StatusBadRequest)
	if details, _ := refused["details"].(map[string]any); refused["code"] != ladoupstream.CodeInvalid || details["field"] != "remote" {
		t.Fatalf("origin as the upstream = %v", refused)
	}

	view = call(http.MethodPut, "", `{"remote":"upstream","branch":"main","checkEnabled":true,"intervalDays":7,"commitThreshold":200,"overlapThreshold":0}`, http.StatusOK)
	if view["remoteUrl"] != upstream || view["ref"] != "refs/remotes/upstream/main" {
		t.Fatalf("saved view = %v", view)
	}

	view = call(http.MethodPost, "/check", "", http.StatusOK)
	last, _ := view["lastCheck"].(map[string]any)
	if last["outcome"] != string(domain.LadoUpstreamNotified) || last["newCommits"] != float64(3) {
		t.Fatalf("checked view = %v", view)
	}
	notices, err := store.ListLadoOrchestratorNotices(ctx, "mer")
	if err != nil || len(notices) != 1 || !strings.HasPrefix(notices[0].Key, "upstream_sync:mer:") {
		t.Fatalf("notices = %+v, %v", notices, err)
	}

	cancel()
	stopped := make(chan struct{})
	go func() {
		sync.Wait()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("the upstream sync loop did not stop after the daemon's context ended")
	}
}
