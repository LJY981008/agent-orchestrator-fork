package sessionmanager

import (
	"context"
	"testing"
	"time"

	claudeagent "github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/claudecode"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladochrome"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// Issue #120: every Claude Code start AO makes turns off the account dialog
// Claude Code 2.1.339 asks when a conversation started by another account is
// resumed.

func wantAccountDialogOff(t *testing.T, who string, env map[string]string) {
	t.Helper()
	if env[domain.LadoClaudeAccountDialogEnv] != "1" {
		t.Fatalf("%s env = %v, want %s=1", who, env, domain.LadoClaudeAccountDialogEnv)
	}
}

func wantNoAccountDialogValue(t *testing.T, who string, env map[string]string) {
	t.Helper()
	if got, ok := env[domain.LadoClaudeAccountDialogEnv]; ok {
		t.Fatalf("%s env %s = %q, want none", who, domain.LadoClaudeAccountDialogEnv, got)
	}
}

// accountDialogResume resumes one Claude Code Chat session whose project env
// is projectEnv, with the Chrome source and no LADO config home, and returns
// the environment the controller started with.
func accountDialogResume(t *testing.T, projectEnv map[string]string) map[string]string {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	ctx := context.Background()
	store := sqlitetest.MustOpenAt(t, t.TempDir())
	if err := store.UpsertProject(ctx, domain.ProjectRecord{
		ID: "proj", Path: t.TempDir(), Config: domain.ProjectConfig{Env: projectEnv},
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	created, err := store.CreateSession(ctx, domain.SessionRecord{
		ProjectID: "proj", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, Mode: domain.SessionModeChat,
		Metadata: domain.SessionMetadata{
			WorkspacePath: t.TempDir(), Branch: "ao/session",
			ProviderConversationID: "92fadfcb-3d31-4dd6-93c1-097bf823cc19", ControllerGeneration: "chat-generation",
		},
		Activity:      domain.Activity{State: domain.ActivityExited, LastActivityAt: now},
		FirstSignalAt: now, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateConversation(ctx, "conversation-1", domain.ConversationScopeSession, "proj", created.ID, now); err != nil {
		t.Fatal(err)
	}
	launcher := &recordingLauncher{}
	manager := New(Deps{
		Runtime: &fakeRuntime{}, Agents: singleAgent{agent: claudeagent.New()}, Workspace: &fakeWorkspace{},
		Store: store, Messenger: &fakeMessenger{}, Chat: launcher,
		Lifecycle: &sqliteTransitionLifecycle{store: store},
		LookPath:  func(string) (string, error) { return "/bin/true", nil },
	})
	manager.SetLadoClaudeChrome(ladochrome.New(ladochrome.Options{DataDir: t.TempDir()}))
	if _, err := manager.ResumeAgentWithMode(ctx, created.ID); err != nil {
		t.Fatalf("ResumeAgentWithMode: %v", err)
	}
	if len(launcher.started) != 1 {
		t.Fatalf("started %d chat controllers, want 1", len(launcher.started))
	}
	return launcher.started[0].Env
}

// A terminal start (prepareWorkspace's applyLadoSetupHome) of the
// orchestrator, a LADO worker and a session of a project without LADO mode all
// get the value.
func TestApplyLadoSetupHomeAccountDialogTerminalStart(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	st := newFakeStore()
	st.sessions["orch"] = domain.SessionRecord{ID: "orch", ProjectID: "lado", Kind: domain.KindOrchestrator, Harness: domain.HarnessClaudeCode}
	st.sessions["worker"] = domain.SessionRecord{ID: "worker", ProjectID: "lado", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, ClientRequestID: "lado:entry-1/1"}
	st.sessions["plain"] = domain.SessionRecord{ID: "plain", ProjectID: "other", Harness: domain.HarnessClaudeCode}
	m := New(Deps{Store: st, Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: fakeAgent{}}})
	m.SetLadoLaunchValues(compactValues(t, map[domain.ProjectID]bool{"lado": true}, nil))

	for _, id := range []domain.SessionID{"orch", "worker", "plain"} {
		env := map[string]string{"PATH": "/bin"}
		if err := m.applyLadoSetupHome(ctx, claude, id, env); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		wantAccountDialogOff(t, string(id), env)
	}
}

// A resumed Chat controller (PrepareControllerEnv) gets the value.
func TestApplyLadoSetupHomeAccountDialogChatResume(t *testing.T) {
	wantAccountDialogOff(t, "resumed chat", accountDialogResume(t, nil))
}

// During a codex → Claude Code switch the stored harness is still codex; the
// value follows the agent being started.
func TestApplyLadoSetupHomeAccountDialogAgentSwitch(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	st := newFakeStore()
	st.sessions["s-1"] = domain.SessionRecord{ID: "s-1", ProjectID: "mer", Harness: domain.HarnessCodex, Mode: domain.SessionModeChat}
	m := New(Deps{Store: st, Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: fakeAgent{}}})
	m.SetLadoClaudeChrome(&recordingChrome{})

	env := map[string]string{"PATH": "/bin"}
	if err := m.applyLadoSetupHome(ctx, claude, "s-1", env); err != nil {
		t.Fatalf("applyLadoSetupHome: %v", err)
	}
	wantAccountDialogOff(t, "switching session", env)
}

// The value needs no record: without a LADO config home a start whose record
// cannot be read still gets it. A Manager with no LADO hook at all (upstream's
// tests) is left as upstream starts it.
func TestApplyLadoSetupHomeAccountDialogMissingRecord(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	for _, tt := range []struct {
		name string
		hook func(m *Manager)
	}{
		{name: "Chrome source only", hook: func(m *Manager) { m.SetLadoClaudeChrome(&recordingChrome{}) }},
		{name: "launch values only", hook: func(m *Manager) {
			m.SetLadoLaunchValues(compactValues(t, map[domain.ProjectID]bool{"lado": true}, nil))
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := New(Deps{Store: newFakeStore(), Agents: testAgentRegistry{domain.HarnessClaudeCode: claude}})
			tt.hook(m)
			env := map[string]string{"PATH": "/bin"}
			if err := m.applyLadoSetupHome(ctx, claude, "missing", env); err != nil {
				t.Fatalf("missing record = %v, want nil", err)
			}
			wantAccountDialogOff(t, "missing record", env)
		})
	}

	bare := New(Deps{Store: newFakeStore(), Agents: testAgentRegistry{domain.HarnessClaudeCode: claude}})
	env := map[string]string{"PATH": "/bin"}
	if err := bare.applyLadoSetupHome(ctx, claude, "missing", env); err != nil {
		t.Fatalf("no LADO hooks = %v, want nil", err)
	}
	wantNoAccountDialogValue(t, "no LADO hooks", env)
}

// LADO's value wins over a project env that turns the dialog back on.
func TestApplyLadoSetupHomeAccountDialogOverridesProjectEnv(t *testing.T) {
	env := accountDialogResume(t, map[string]string{domain.LadoClaudeAccountDialogEnv: "0"})
	wantAccountDialogOff(t, "project env 0", env)
}

// A Codex start does not get Claude's variable.
func TestApplyLadoSetupHomeAccountDialogNotForCodex(t *testing.T) {
	ctx := context.Background()
	st := newFakeStore()
	st.sessions["codex"] = domain.SessionRecord{ID: "codex", ProjectID: "lado", Harness: domain.HarnessCodex}
	m := New(Deps{Store: st, Agents: testAgentRegistry{domain.HarnessClaudeCode: claudeagent.New(), domain.HarnessCodex: fakeAgent{}}})
	m.SetLadoLaunchValues(compactValues(t, map[domain.ProjectID]bool{"lado": true}, nil))
	m.SetLadoClaudeChrome(&recordingChrome{})

	env := map[string]string{"PATH": "/bin"}
	if err := m.applyLadoSetupHome(ctx, fakeAgent{}, "codex", env); err != nil {
		t.Fatal(err)
	}
	wantNoAccountDialogValue(t, "codex", env)
}
