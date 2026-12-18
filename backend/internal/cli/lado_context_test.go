package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladocontext"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

func writeLadoContextFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ladoContextFixture stores two sessions of a task, a LADO execution worker
// with its own Claude home and a plan critic on the base folder, with their
// prompts and transcripts.
func ladoContextFixture(t *testing.T) (testConfig, string, domain.SessionID, domain.SessionID) {
	t.Helper()
	ctx := context.Background()
	cfg := setConfigEnv(t)
	store, err := sqlite.Open(cfg.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC)
	if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: "ao", Path: "/tmp/ao", RegisteredAt: now}); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(t.TempDir(), "worktrees", "ao-7")
	create := func(clientRequestID, conversation string) domain.SessionID {
		rec := domain.SessionRecord{
			ProjectID: "ao", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode,
			Activity:        domain.Activity{State: domain.ActivityActive, LastActivityAt: now},
			ClientRequestID: clientRequestID, ClientRequestHash: "hash-" + clientRequestID,
			CreatedAt: now, UpdatedAt: now,
		}
		rec.Metadata.WorkspacePath = folder
		rec.Metadata.ProviderConversationID = conversation
		got, err := store.CreateSession(ctx, rec)
		if err != nil {
			t.Fatal(err)
		}
		return got.ID
	}
	worker := create("lado:lado-q-1/1", "own-conversation")
	critic := create("lado:plan/req-1/critique/1", "")
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	writeLadoContextFile(t, filepath.Join(cfg.dataDir, "prompts", string(worker), "system.md"),
		"## Worker Role\n\nwork\n## Project knowledge (LADO)\nlead\n### 코드 지도 (map)\n- a\n")
	writeLadoContextFile(t, filepath.Join(cfg.dataDir, "prompts", string(critic), "system.md"), "## Worker Role\n")

	// The worker's LADO home: one skill and a projects folder with its own
	// transcript and an earlier one of another session in the same folder.
	home := filepath.Join(cfg.dataDir, "lado", "homes", string(worker), "claude")
	writeLadoContextFile(t, filepath.Join(home, "skills", "alpha", "SKILL.md"), "---\ndescription: Alpha\n---\n")
	writeLadoContextFile(t, filepath.Join(home, "settings.json"), `{"autoMemoryEnabled":false}`)
	key := ladocontext.ProjectKey(folder)
	writeLadoContextFile(t, filepath.Join(home, "projects", key, "other.jsonl"),
		`{"type":"assistant","timestamp":"2026-12-17T01:00:01Z","message":{"usage":{"input_tokens":9,"cache_creation_input_tokens":9,"cache_read_input_tokens":9}}}`+"\n")
	writeLadoContextFile(t, filepath.Join(home, "projects", key, "own-conversation.jsonl"),
		`{"type":"user","timestamp":"2026-12-17T01:00:02Z"}`+"\n"+
			`{"type":"assistant","timestamp":"2026-12-17T01:00:03Z","message":{"usage":{"input_tokens":3,"cache_creation_input_tokens":40000,"cache_read_input_tokens":12000,"output_tokens":7}}}`+"\n")

	// The base folder the critic uses: CLAUDE.md, auto memory and the only
	// transcript after the session started.
	base := filepath.Join(t.TempDir(), "claude")
	writeLadoContextFile(t, filepath.Join(base, "CLAUDE.md"), "personal\n")
	writeLadoContextFile(t, filepath.Join(base, "projects", key, "memory", "MEMORY.md"), "- memo\n")
	writeLadoContextFile(t, filepath.Join(base, ".claude.json"), `{"mcpServers":{"x":{},"y":{}}}`)
	writeLadoContextFile(t, filepath.Join(base, "projects", key, "critic.jsonl"),
		`{"type":"assistant","timestamp":"2026-12-17T01:00:04Z","message":{"usage":{"input_tokens":1,"cache_creation_input_tokens":2,"cache_read_input_tokens":3}}}`+"\n")
	return cfg, base, worker, critic
}

func TestLadoContextMeasuresTaskSessionsJSON(t *testing.T) {
	cfg, base, worker, critic := ladoContextFixture(t)
	body := `{"taskId":"lado-task-1","sessions":[{"sessionId":"` + string(worker) + `","role":"worker"},{"sessionId":"` + string(critic) + `","role":"critic"},{"sessionId":"gone","role":"designer"}]}`
	srv, req := ladoTimingsServer(t, http.StatusOK, body)
	writeRunFileFor(t, cfg, srv)
	out, errOut, err := executeCLI(t, aliveDeps(), "lado", "context", "--task", "lado-task-1", "--claude-dir", base, "--json")
	if err != nil {
		t.Fatalf("context: %v\nstderr=%s", err, errOut)
	}
	if req.URL.Path != "/api/v1/lado/tasks/lado-task-1/timings" {
		t.Fatalf("request = %s", req.URL)
	}
	var got []ladoContextSession
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("decode %q: %v", out, err)
	}
	if len(got) != 3 {
		t.Fatalf("sessions = %+v", got)
	}
	w := got[0]
	if !w.Found || w.Role != "worker" || !w.LadoHome || w.Home.Skills.Count != 1 || !w.Home.AutoMemoryOff {
		t.Fatalf("worker = %+v", w)
	}
	if w.Transcript == nil || !w.Transcript.Exact || filepath.Base(w.Transcript.Path) != "own-conversation.jsonl" || w.FirstCall != 3+40000+12000 {
		t.Fatalf("worker first call = %+v %d", w.Transcript, w.FirstCall)
	}
	if len(w.Prompt) != 2 || w.Prompt[1].Heading != ladocontext.KnowledgeHeading || len(w.Prompt[1].Subsections) != 2 {
		t.Fatalf("worker prompt = %+v", w.Prompt)
	}
	c := got[1]
	if c.Role != "critic" || c.LadoHome || c.Home.MarkdownBytes != 9 || c.Home.Memory == nil || c.Home.MCPServers != 2 {
		t.Fatalf("critic = %+v", c)
	}
	if c.Transcript == nil || c.Transcript.Exact || c.FirstCall != 6 {
		t.Fatalf("critic first call = %+v %d", c.Transcript, c.FirstCall)
	}
	if got[2].Found || got[2].Role != "designer" {
		t.Fatalf("missing session = %+v", got[2])
	}
}

func TestLadoContextSessionTable(t *testing.T) {
	_, base, worker, critic := ladoContextFixture(t)
	out, errOut, err := executeCLI(t, aliveDeps(), "lado", "context", "--session", string(worker), "--session", string(critic), "--claude-dir", base, "--sections")
	if err != nil {
		t.Fatalf("context: %v\nstderr=%s", err, errOut)
	}
	for _, want := range []string{
		"SESSION", "FIRST CALL", "IN+CC+CR",
		string(worker), "worker", "lado", "1/5B", "52003", "3+40000+12000",
		string(critic), "critic", "base", "6 (by time)", "7",
		"system prompt", "## Worker Role", "### 코드 지도 (map)", "(before the first heading)",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
}

func TestLadoContextUsage(t *testing.T) {
	setConfigEnv(t)
	for _, args := range [][]string{
		{"lado", "context"},
		{"lado", "context", "--task", "t", "--session", "s"},
	} {
		if _, _, err := executeCLI(t, aliveDeps(), args...); err == nil || !strings.Contains(err.Error(), "exactly one of --task or --session") {
			t.Fatalf("%v: err = %v", args, err)
		}
	}
}

func TestLadoContextRole(t *testing.T) {
	for id, want := range map[string]string{
		"lado:plan/req-1/design/1":    "designer",
		"lado:plan/req-1/critique/2":  "critic",
		"lado:lado-q-1/1":             "worker",
		"lado:lado-q-1/back/1":        "part",
		"lado:lado-q-1/merge-back/1":  "merge",
		"lado:lado-q-1/integration/1": "integration",
		"lado:lado-q-1/_resolve/1":    "resolve",
		"lado:garden/ao/run-1/1":      "gardener",
		"lado:judge/check-1/1":        "judge",
		"lado:part-review/review-1":   "part-review",
		"lado:selfwatch/ao/3/1":       "selfwatch",
		"":                            "non-lado worker",
	} {
		if got := ladoContextRole(id, domain.KindWorker); got != want {
			t.Errorf("role(%q) = %q, want %q", id, got, want)
		}
	}
}
