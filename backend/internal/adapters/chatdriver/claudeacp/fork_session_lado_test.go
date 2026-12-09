package claudeacp

// LADO fork: a Claude Code session LADO manages runs on a config home of its
// own, <state>/lado/homes/<session>/claude, whose projects/ is a link to the
// base folder's (ladosetup/home.go). A fork's target environment names the
// fork's home, so ForkIntoWorkspace must find the original's transcript, and
// DeleteWorkspaceFork the fork's copy, through that link (#138).

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/claudecode"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// ladoForkHome lays out a base Claude folder and the fork session's LADO
// config home over it, as ladosetup builds one: projects/ in the home is a
// link to the base's.
func ladoForkHome(t *testing.T, fork string) (base, home string) {
	t.Helper()
	root := realDir(t)
	base = filepath.Join(root, "accounts", "claude-1")
	if err := os.MkdirAll(filepath.Join(base, "projects"), 0o700); err != nil {
		t.Fatal(err)
	}
	home = filepath.Join(root, "lado", "homes", fork, "claude")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(base, "projects"), filepath.Join(home, "projects")); err != nil {
		t.Fatal(err)
	}
	return base, home
}

// lastEnv is the value the child process sees for key: the last one set.
func lastEnv(env []string, key string) string {
	value := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, key+"="); ok {
			value = v
		}
	}
	return value
}

func TestLadoForkHomeFindsTheOriginalThroughTheHome(t *testing.T) {
	// The daemon's own Claude folder must not be where the fork looks.
	t.Setenv("CLAUDE_CONFIG_DIR", realDir(t))
	cases := []struct {
		name, upTo, wantCut string
	}{
		{name: "latest turn"},
		{name: "older turn", upTo: "msg_A", wantCut: "a2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base, home := ladoForkHome(t, "mer-2")
			src, dst := realDir(t), realDir(t)
			// The original's transcript is in the base, where its own session
			// (on its own LADO home over the same base) wrote it.
			source := filepath.Join(base, "projects", claudeProjectKey(src), "source-id.jsonl")
			lines := []map[string]any{
				{"type": "user", "uuid": "u1", "cwd": src, "message": map[string]any{"role": "user", "content": "hi"}},
				{"type": "assistant", "uuid": "a1", "cwd": src, "message": map[string]any{"id": "msg_A"}},
				{"type": "assistant", "uuid": "a2", "cwd": src, "message": map[string]any{"id": "msg_A"}},
				{"type": "assistant", "uuid": "b1", "cwd": src, "message": map[string]any{"id": "msg_B"}},
			}
			var body []byte
			for _, line := range lines {
				b, err := json.Marshal(line)
				if err != nil {
					t.Fatal(err)
				}
				body = append(append(body, b...), '\n')
			}
			if err := os.MkdirAll(filepath.Dir(source), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(source, body, 0o600); err != nil {
				t.Fatal(err)
			}

			var gotConfig, gotCut string
			restore := runForkScript
			runForkScript = func(_ context.Context, env []string, sourceID, dir, upTo string) (string, error) {
				gotConfig, gotCut = lastEnv(env, "CLAUDE_CONFIG_DIR"), upTo
				// The SDK reads the source from the config folder it is given
				// and writes the child beside it.
				folder := filepath.Join(gotConfig, "projects", claudeProjectKey(dir))
				if _, err := os.Stat(filepath.Join(folder, sourceID+".jsonl")); err != nil {
					return "", err
				}
				child, err := json.Marshal(map[string]any{"type": "user", "sessionId": "child-id", "cwd": dir, "uuid": "c1"})
				if err != nil {
					return "", err
				}
				return "child-id", os.WriteFile(filepath.Join(folder, "child-id.jsonl"), append(child, '\n'), 0o600)
			}
			defer func() { runForkScript = restore }()

			env := map[string]string{"CLAUDE_CONFIG_DIR": home, "CLAUDE_SECURESTORAGE_CONFIG_DIR": base}
			d := &checkpointDriver{plugin: claudecode.New()}
			id, err := d.ForkIntoWorkspace(context.Background(), "source-id", src, tc.upTo, ports.ChatStartConfig{WorkspacePath: dst, Env: env})
			if err != nil {
				t.Fatalf("ForkIntoWorkspace through the LADO home: %v", err)
			}
			if id != "child-id" || gotConfig != home || gotCut != tc.wantCut {
				t.Fatalf("id=%q config=%q cut=%q, want child-id, the fork's LADO home and cut %q", id, gotConfig, gotCut, tc.wantCut)
			}
			// The copy lands in the base, under the fork's worktree.
			copied := filepath.Join(base, "projects", claudeProjectKey(dst), "child-id.jsonl")
			moved, err := os.ReadFile(copied)
			if err != nil {
				t.Fatalf("fork copy not in the base: %v", err)
			}
			if !strings.Contains(string(moved), `"cwd":"`+dst+`"`) {
				t.Fatalf("fork copy still names the original's worktree: %s", moved)
			}
			if _, err := os.Stat(filepath.Join(base, "projects", claudeProjectKey(src), "child-id.jsonl")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("child left beside the original: %v", err)
			}
			if after, _ := os.ReadFile(source); string(after) != string(body) {
				t.Fatal("the original's transcript changed")
			}

			// The fork's cleanup finds its copy through the same home.
			if err := d.DeleteWorkspaceFork(context.Background(), id, dst, env); err != nil {
				t.Fatalf("DeleteWorkspaceFork through the LADO home: %v", err)
			}
			if _, err := os.Stat(copied); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("fork copy left in the base: %v", err)
			}
			if _, err := os.Stat(source); err != nil {
				t.Fatalf("cleanup removed the original's transcript: %v", err)
			}
		})
	}
}
