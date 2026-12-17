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
// from the mark (service/chat ladoStartsReadOnly) when the gate cannot read
// the session. A real Codex Chat spawn carries the mark both in its base
// environment (ChatStart.Env, which chatMCPServers marks and the Chat service
// judges before PrepareControllerEnv) and in the launch environment
// PrepareControllerEnv returns (applyLadoCodexSetup). A self-watch analyst
// carries its own mark too, in both (#170). Another Codex worker's carries
// neither.
func TestCodexChatSpawnOfAReadOnlyLadoSessionCarriesTheMark(t *testing.T) {
	for _, tc := range []struct {
		name, clientRequestID, want, analyst string
	}{
		{"designer", domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleDesigner, 1), "1", ""},
		{"critic", domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleCritic, 2), "1", ""},
		{"gardener", domain.LadoGardenerClientRequestID(chatTestProject, "run-1", 1), "1", ""},
		{"self-watch analyst", domain.LadoSelfAnalystClientRequestID(chatTestProject, 7, 1), "1", "1"},
		{"execution worker", "lado:lado-queue-1/1", "", ""},
		{"another worker", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			launcher := &baseEnvLauncher{}
			m, _, _ := newChatManager(t, launcher)
			m.SetLadoSetupHome(&fakeLadoHome{home: t.TempDir()})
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
				t.Errorf("base env %s = %q, want %q", domain.LadoPlanWorkerEnv, got, tc.want)
			}
			if got := start.Env[domain.LadoPlanWorkerEnv]; got != tc.want {
				t.Errorf("launch env %s = %q, want %q", domain.LadoPlanWorkerEnv, got, tc.want)
			}
			if got := launcher.baseEnvs[0][domain.LadoSelfAnalystEnv]; got != tc.analyst {
				t.Errorf("base env %s = %q, want %q", domain.LadoSelfAnalystEnv, got, tc.analyst)
			}
			if got := start.Env[domain.LadoSelfAnalystEnv]; got != tc.analyst {
				t.Errorf("launch env %s = %q, want %q", domain.LadoSelfAnalystEnv, got, tc.analyst)
			}
		})
	}
}

// applyLadoSetupHome marks a Codex read-only LADO session as it marks a
// Claude Code one, and a record it cannot read fails the start while LADO
// manages setup homes; without LADO's wiring a Codex start is left alone.
func TestApplyLadoSetupHomeMarksCodexReadOnlySessions(t *testing.T) {
	ctx := context.Background()
	codex := fakeAgent{}
	st := newFakeStore()
	st.sessions["plan-1"] = domain.SessionRecord{ID: "plan-1", ProjectID: "mer", ClientRequestID: domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleDesigner, 1)}
	st.sessions["garden-1"] = domain.SessionRecord{ID: "garden-1", ProjectID: "mer", ClientRequestID: domain.LadoGardenerClientRequestID("mer", "run-1", 1)}
	st.sessions["s-1"] = domain.SessionRecord{ID: "s-1", ProjectID: "mer", ClientRequestID: "lado:lado-queue-1/1"}
	registry := testAgentRegistry{domain.HarnessCodex: codex}

	m := New(Deps{Store: st, Agents: registry})
	m.SetLadoSetupHome(&fakeLadoHome{home: t.TempDir()})
	for id, want := range map[domain.SessionID]string{"plan-1": "1", "garden-1": "1", "s-1": ""} {
		env := map[string]string{"PATH": "/bin"}
		if err := m.applyLadoSetupHome(ctx, codex, id, env); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if env[domain.LadoPlanWorkerEnv] != want {
			t.Errorf("%s: %s = %q, want %q", id, domain.LadoPlanWorkerEnv, env[domain.LadoPlanWorkerEnv], want)
		}
	}
	missing := map[string]string{}
	if err := m.applyLadoSetupHome(ctx, codex, "missing", missing); err == nil || len(missing) != 0 {
		t.Fatalf("a Codex start whose record is unreadable = %v, env %v; want it failed and unmarked", err, missing)
	}

	bare := New(Deps{Store: st, Agents: registry})
	for _, id := range []domain.SessionID{"plan-1", "missing"} {
		env := map[string]string{}
		if err := bare.applyLadoSetupHome(ctx, codex, id, env); err != nil || len(env) != 0 {
			t.Fatalf("%s without LADO's wiring = %v, env %v; want it left alone", id, err, env)
		}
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
