package sessionmanager

// LADO fork: a fork's agent copies the original's conversation with the
// environment it is handed in ports.ForkTarget (claudeacp.ForkIntoWorkspace
// and the terminal fork read CLAUDE_CONFIG_DIR from it). That environment must
// already name the fork session's LADO config home, so applyLadoSetupHome has
// to run before the fork is prepared, on the terminal and the Chat path
// alike (#138).

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// sessionLadoHome makes lado point each session at its own home under root,
// <root>/lado/homes/<session>/claude, as ladosetup does.
func sessionLadoHome(lado *fakeLadoHome, root string) {
	lado.before = func(in ports.LadoSetupHomeInput) {
		lado.home = filepath.Join(root, "lado", "homes", string(in.SessionID), "claude")
	}
}

// checkForkTarget reports a fork target whose environment does not name the
// fork session's LADO home, or a home LADO had not built for it by then.
func checkForkTarget(t *testing.T, lado *fakeLadoHome, root string, target ports.ForkTarget) {
	t.Helper()
	want := filepath.Join(root, "lado", "homes", string(target.SessionID), "claude")
	if got := target.Env["CLAUDE_CONFIG_DIR"]; got != want {
		t.Errorf("fork target CLAUDE_CONFIG_DIR = %q, want the fork's LADO home %q", got, want)
	}
	if got := target.Env["CLAUDE_SECURESTORAGE_CONFIG_DIR"]; got != "/login" {
		t.Errorf("fork target CLAUDE_SECURESTORAGE_CONFIG_DIR = %q, want the home's login folder", got)
	}
	built := false
	for _, call := range lado.calls {
		built = built || call.SessionID == target.SessionID
	}
	if !built {
		t.Errorf("the fork was prepared before LADO built %s's home (calls %+v)", target.SessionID, lado.calls)
	}
}

func TestLadoForkPrepareTerminalGetsTheForksHome(t *testing.T) {
	m, _, _, _ := newManager()
	root := t.TempDir()
	lado := &fakeLadoHome{}
	sessionLadoHome(lado, root)
	m.SetLadoSetupHome(lado)

	var target ports.ForkTarget
	prepared := false
	rec, _, _, err := m.Spawn(context.Background(), ports.SpawnConfig{
		ProjectID: "mer", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode,
		RequestedMode: domain.SessionModeTUI,
		Fork: &ports.SpawnFork{SourceSessionID: "mer-0", StartPoint: "abc", PrepareTerminal: func(_ context.Context, got ports.ForkTarget) (ports.ForkTerminalLaunch, error) {
			target, prepared = got, true
			checkForkTarget(t, lado, root, got)
			return ports.ForkTerminalLaunch{Argv: []string{"launch"}, AgentSessionID: "forked-native"}, nil
		}},
	})
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if !prepared || target.SessionID != rec.ID {
		t.Fatalf("fork prepared = %v for %q, want the fork session %q", prepared, target.SessionID, rec.ID)
	}
}

func TestLadoForkPrepareChatGetsTheForksHome(t *testing.T) {
	launcher := &recordingLauncher{}
	m, _, _ := newChatManager(t, launcher)
	root := t.TempDir()
	lado := &fakeLadoHome{}
	sessionLadoHome(lado, root)
	m.SetLadoSetupHome(lado)

	var target ports.ForkTarget
	prepared := false
	rec, _, _, err := m.Spawn(context.Background(), ports.SpawnConfig{
		ProjectID: chatTestProject, Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode,
		RequestedMode: domain.SessionModeChat,
		Fork: &ports.SpawnFork{SourceSessionID: "mer-0", StartPoint: "abc", PrepareChat: func(_ context.Context, got ports.ForkTarget) (string, error) {
			target, prepared = got, true
			checkForkTarget(t, lado, root, got)
			return "forked-conversation", nil
		}},
	})
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if !prepared || target.SessionID != rec.ID {
		t.Fatalf("fork prepared = %v for %q, want the fork session %q", prepared, target.SessionID, rec.ID)
	}
	if len(launcher.started) != 1 || launcher.started[0].ProviderConversationID != "forked-conversation" {
		t.Fatalf("started = %+v, want the fork's conversation", launcher.started)
	}
	// The controller starts on the same home.
	if got := launcher.started[0].Env["CLAUDE_CONFIG_DIR"]; got != target.Env["CLAUDE_CONFIG_DIR"] {
		t.Fatalf("controller CLAUDE_CONFIG_DIR = %q, want the fork's home %q", got, target.Env["CLAUDE_CONFIG_DIR"])
	}
}
