package sessionmanager

import (
	"context"
	"maps"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// A Codex plan worker, critic or gardener runs in the rules' ceiling,
// bypass-permissions included (#171), and the Chat service starts it read-only
// from the launch environment's mark when the gate cannot read the session
// (service/chat ladoStartsReadOnly). Codex gets no Claude config home
// (applyLadoSetupHome returns early for it), so the mark must come from the
// Chat base environment, which chatMCPServers marks for every harness. The
// Chat start of a real Codex spawn carries it; another Codex worker's does
// not.
//
// The Chat service judges read-only on that base environment (ChatStart.Env)
// before it calls PrepareControllerEnv, so baseEnvLauncher records it as the
// session manager passed it.
func TestCodexChatSpawnOfAReadOnlyLadoSessionCarriesTheMark(t *testing.T) {
	for _, tc := range []struct {
		name, clientRequestID, want string
	}{
		{"designer", domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleDesigner, 1), "1"},
		{"critic", domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleCritic, 2), "1"},
		{"gardener", domain.LadoGardenerClientRequestID(chatTestProject, "run-1", 1), "1"},
		{"execution worker", "lado:lado-queue-1/1", ""},
		{"another worker", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			launcher := &baseEnvLauncher{}
			m, _, _ := newChatManager(t, launcher)
			if _, _, _, err := m.Spawn(t.Context(), ports.SpawnConfig{
				ProjectID: chatTestProject, Kind: domain.KindWorker, Harness: domain.HarnessCodex,
				RequestedMode: domain.SessionModeChat, ClientRequestID: tc.clientRequestID,
				AgentConfig: ports.AgentConfig{Permissions: domain.PermissionModeBypassPermissions},
			}); err != nil {
				t.Fatalf("Spawn: %v", err)
			}
			if len(launcher.started) != 1 || len(launcher.baseEnvs) != 1 {
				t.Fatalf("Chat starts = %d, want 1", len(launcher.started))
			}
			start := launcher.started[0]
			if start.Harness != domain.HarnessCodex || start.Permissions != domain.PermissionModeBypassPermissions {
				t.Fatalf("started %s in %q, want Codex in bypass-permissions", start.Harness, start.Permissions)
			}
			if got := launcher.baseEnvs[0][domain.LadoPlanWorkerEnv]; got != tc.want {
				t.Fatalf("Chat start env %s = %q, want %q", domain.LadoPlanWorkerEnv, got, tc.want)
			}
		})
	}
}

// baseEnvLauncher is recordingLauncher that also keeps each start's base
// environment, before PrepareControllerEnv replaces it.
type baseEnvLauncher struct {
	recordingLauncher
	baseEnvs []map[string]string
}

func (l *baseEnvLauncher) StartChat(ctx context.Context, cfg ChatStart) (ChatStarted, error) {
	l.baseEnvs = append(l.baseEnvs, maps.Clone(cfg.Env))
	return l.recordingLauncher.StartChat(ctx, cfg)
}
