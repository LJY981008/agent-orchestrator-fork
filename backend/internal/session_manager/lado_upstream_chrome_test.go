package sessionmanager

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	claudeagent "github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/claudecode"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladochrome"
)

// A LADO worker never gets the user's own Chrome: whatever AO's app-wide
// Claude in Chrome choice, Claude's own setting and the project say, its
// controller starts with the switch off and no --chrome argument (#214).
func TestLadoWorkerGetsNoClaudeInChromeUnderAnyUpstreamChoice(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	st := newFakeStore()
	st.sessions["lado-1"] = domain.SessionRecord{
		ID: "lado-1", ProjectID: "mer", Harness: domain.HarnessClaudeCode, Mode: domain.SessionModeChat, ClientRequestID: "lado:lado-queue-1/1",
	}
	config := t.TempDir()
	t.Setenv(domain.LadoClaudeChromeEnv, "") // a LADO worker running this test has it off
	// Claude's own setting turns it on: without a switch it would mean --chrome.
	if err := os.WriteFile(filepath.Join(config, ".claude.json"), []byte(`{"claudeInChromeDefaultEnabled":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if claudeagent.ClaudeInChromeArgs(map[string]string{"CLAUDE_CONFIG_DIR": config}, t.TempDir()) == nil {
		t.Fatal("the fixture's Claude setting does not ask for --chrome")
	}
	for name, mode := range map[string]domain.ClaudeInChromeMode{
		"follow": domain.ClaudeInChromeFollow, "on": domain.ClaudeInChromeOn, "off": domain.ClaudeInChromeOff,
	} {
		for _, project := range []string{"", "1"} {
			t.Run(name+"/project="+project, func(t *testing.T) {
				m := New(Deps{Store: st, Agents: testAgentRegistry{domain.HarnessClaudeCode: claude}})
				m.SetLadoClaudeChrome(ladochrome.New(ladochrome.Options{DataDir: t.TempDir()}))
				m.SetClaudeInChrome(func(context.Context) domain.ClaudeInChromeMode { return mode },
					func(domain.ClaudeInChromeMode, map[string]string, string) bool { return true })
				env := map[string]string{"CLAUDE_CONFIG_DIR": config}
				if project != "" {
					env[domain.LadoClaudeChromeEnv] = project
				}
				// The order of every Chat start.
				m.augmentAgentRuntimeEnv(claude, env)
				if err := m.applyLadoSetupHome(ctx, claude, "lado-1", env); err != nil {
					t.Fatal(err)
				}
				if env[domain.LadoClaudeChromeEnv] != "0" {
					t.Fatalf("%s = %q, want 0", domain.LadoClaudeChromeEnv, env[domain.LadoClaudeChromeEnv])
				}
				if args := claudeagent.ClaudeInChromeArgs(env, t.TempDir()); args != nil {
					t.Fatalf("Claude arguments = %v, want no --chrome", args)
				}
			})
		}
	}
}

// A resumed subagent runs on LADO's config home as every resumed chat does, so
// its first start must too, or its conversation is not where the resume looks.
func TestSubagentStartsOnTheLadoHome(t *testing.T) {
	launcher := &recordingLauncher{}
	m, st, _ := newChatManager(t, launcher)
	m.agents = singleAgent{agent: claudeagent.New()}
	m.modelCatalog = tuningCatalog{catalog: ports.AgentModelCatalog{}}
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	home := &fakeLadoHome{home: t.TempDir()}
	m.SetLadoSetupHome(home)
	deferred := deferredBackground(m)
	parent := subagentParent(t, st, ports.PermissionModeAuto)
	cfg := subagentConfig(parent.ID)
	cfg.Harness = domain.HarnessClaudeCode

	rec, _, _, err := m.Spawn(ctx, cfg)
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	for _, work := range *deferred {
		work()
	}
	if len(launcher.started) != 1 || launcher.started[0].Env["CLAUDE_CONFIG_DIR"] != home.home {
		t.Fatalf("started = %+v, want one chat on %s", launcher.started, home.home)
	}
	env, err := launcher.started[0].PrepareControllerEnv(ctx, st.sessions[rec.ID].ControllerOwner())
	if err != nil {
		t.Fatalf("PrepareControllerEnv: %v", err)
	}
	if env["CLAUDE_CONFIG_DIR"] != home.home {
		t.Fatalf("controller config home = %q, want %s", env["CLAUDE_CONFIG_DIR"], home.home)
	}
	for _, call := range home.calls {
		if call.SessionID != rec.ID {
			t.Fatalf("home asked for %s, want the subagent %s", call.SessionID, rec.ID)
		}
	}
}
