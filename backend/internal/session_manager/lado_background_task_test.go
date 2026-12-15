package sessionmanager

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

type recordingBackgroundUsage struct {
	ids []domain.SessionID
}

func (u *recordingBackgroundUsage) RecordBackgroundTask(_ context.Context, id domain.SessionID, _ domain.AgentHarness, _ string) error {
	u.ids = append(u.ids, id)
	return nil
}

// A LADO background call runs with the harness and model it was given, in a
// throwaway workspace under the data dir, without the session env, and the
// session-scoped usage recording skips its synthetic record.
func TestRunLadoBackgroundTaskUsesHarnessModelAndSkipsUsage(t *testing.T) {
	launcher := &recordingLauncher{}
	m, _, _ := newChatManager(t, launcher)
	usage := &recordingBackgroundUsage{}
	m.SetBackgroundTaskUsage(usage)

	out, err := m.RunLadoBackgroundTask(context.Background(), domain.HarnessCodex, "gpt-x", chatTestProject, "system", "draft rules")
	if err != nil {
		t.Fatal(err)
	}
	if out != "Generated title" {
		t.Fatalf("output = %q", out)
	}
	if len(launcher.background) != 1 {
		t.Fatalf("background calls = %d, want 1", len(launcher.background))
	}
	if launcher.backgroundHarnesses[0] != domain.HarnessCodex {
		t.Fatalf("harness = %q, want codex", launcher.backgroundHarnesses[0])
	}
	cfg := launcher.background[0]
	if cfg.Model != "gpt-x" || cfg.Effort != "" {
		t.Fatalf("model, effort = %q, %q; want gpt-x and the provider's default", cfg.Model, cfg.Effort)
	}
	if cfg.SystemPrompt != "system" || launcher.backgroundPrompts[0] != "draft rules" {
		t.Fatalf("prompts = %q, %q", cfg.SystemPrompt, launcher.backgroundPrompts[0])
	}
	root := filepath.Join(m.dataDir, "background-tasks")
	if !strings.HasPrefix(cfg.WorkspacePath, root+string(filepath.Separator)) {
		t.Fatalf("workspace = %q, want a temp folder under %q", cfg.WorkspacePath, root)
	}
	if _, ok := cfg.Env[EnvSessionID]; ok {
		t.Fatalf("env carries %s = %q", EnvSessionID, cfg.Env[EnvSessionID])
	}
	if len(usage.ids) != 0 {
		t.Fatalf("usage recorded for the synthetic record: %v", usage.ids)
	}
}

// The usage hook leaves session background calls as they were.
func TestRunLadoBackgroundTaskHookKeepsSessionUsage(t *testing.T) {
	launcher := &recordingLauncher{}
	m, st, _ := newChatManager(t, launcher)
	usage := &recordingBackgroundUsage{}
	m.SetBackgroundTaskUsage(usage)
	id := domain.SessionID("mer-1")
	st.sessions[id] = domain.SessionRecord{ID: id, Harness: domain.HarnessClaudeCode, ProjectID: chatTestProject}

	if _, err := m.RunBackgroundTask(context.Background(), id, "title only", "do the thing"); err != nil {
		t.Fatal(err)
	}
	if len(usage.ids) != 1 || usage.ids[0] != id {
		t.Fatalf("usage recorded for %v, want [%s]", usage.ids, id)
	}
}

func TestIsLadoBackgroundTaskID(t *testing.T) {
	for id, want := range map[domain.SessionID]bool{
		"lado-rules-1234": true,
		"mer-1":           false,
		"lado-1":          false,
		"":                false,
	} {
		if got := isLadoBackgroundTaskID(id); got != want {
			t.Errorf("isLadoBackgroundTaskID(%q) = %v, want %v", id, got, want)
		}
	}
}
