package claudecode

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/hooksjson"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// The send gate (#282) answers every PreToolUse of a LADO Chat session, so
// each LADO mark installs it without a matcher; an unmarked Chat session
// keeps upstream's artifact-only matcher.
func TestLadoChatLaunchInstallsTheSendGate(t *testing.T) {
	const preToolUse = claudeHookCommandPrefix + "pre-tool-use"
	marks := map[string]map[string]string{"unmarked": {}}
	for _, mark := range []string{
		domain.LadoPlanWorkerEnv, domain.LadoWorkerEnv, domain.LadoReadOnlyAutomationEnv,
		domain.LadoWorkerAutomationEnv, domain.LadoOrchestratorEnv,
	} {
		marks[mark] = map[string]string{mark: "1"}
	}
	for name, env := range marks {
		t.Run(name, func(t *testing.T) {
			workspace := t.TempDir()
			cfg := ports.WorkspaceHookConfig{DataDir: t.TempDir(), SessionID: "sess-1", WorkspacePath: workspace, ChatMode: true, Env: env}
			if err := (&Plugin{resolvedBinary: "claude"}).GetAgentHooks(context.Background(), cfg); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(workspace, ".claude", "settings.local.json"))
			if err != nil {
				t.Fatal(err)
			}
			var config struct {
				Hooks map[string][]hooksjson.MatcherGroup `json:"hooks"`
			}
			if err := json.Unmarshal(data, &config); err != nil {
				t.Fatal(err)
			}
			if got := countClaudeHookCommand(config.Hooks["PreToolUse"], preToolUse); got != 1 {
				t.Fatalf("PreToolUse hook count = %d, want 1: %s", got, data)
			}
			matcher := matcherForCommand(config.Hooks["PreToolUse"], preToolUse)
			if name == "unmarked" {
				if matcher == nil || *matcher != claudeArtifactToolMatcher {
					t.Fatalf("unmarked matcher = %v, want the artifact matcher", matcher)
				}
				return
			}
			if matcher != nil {
				t.Fatalf("matcher = %q, want none so every tool call reaches the gate", *matcher)
			}
		})
	}
}
