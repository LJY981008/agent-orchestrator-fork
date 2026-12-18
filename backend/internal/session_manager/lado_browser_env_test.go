package sessionmanager

import (
	"context"
	"testing"

	claudeagent "github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/claudecode"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// ladoBrowserRoleIDs are the client request ids of every kind of session the
// browser mark has to decide about (#189), with whether it gets the mark.
func ladoBrowserRoleIDs() map[domain.SessionID]struct {
	crid string
	want bool
} {
	const entry = domain.LadoQueueEntryID("lado-queue-1")
	type row = struct {
		crid string
		want bool
	}
	return map[domain.SessionID]row{
		"single":      {domain.LadoClientRequestID(entry, 1), true},
		"part":        {domain.LadoRunClientRequestID(domain.LadoRunRequest{Entry: entry, Role: domain.LadoRolePart, Part: "scm", Attempt: 1}), true},
		"integration": {domain.LadoRunClientRequestID(domain.LadoRunRequest{Entry: entry, Role: domain.LadoRoleIntegration, Attempt: 1}), true},
		"merge":       {domain.LadoRunClientRequestID(domain.LadoRunRequest{Entry: entry, Role: domain.LadoRoleMerge, Part: "scm", Attempt: 1}), false},
		"resolve":     {domain.LadoResolveClientRequestID(entry, 1), false},
		"designer":    {domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleDesigner, 1), false},
		"critic":      {domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleCritic, 1), false},
		"gardener":    {domain.LadoGardenerClientRequestID("mer", "run-1", 1), false},
		"judge":       {domain.LadoJudgeClientRequestID("check-1", 1), false},
		"reviewer":    {domain.LadoPartReviewerClientRequestID("review-1"), false},
		"plain":       {"", false},
		"other":       {"client-7", false},
	}
}

// A single, part or integration worker's Claude Code and Codex launches carry
// AO_LADO_BROWSER=1; every other session loses the value it inherited.
func TestApplyLadoSetupHomeMarksLadoBrowserRoles(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	codex := fakeAgent{}
	st := newFakeStore()
	st.projects["mer"] = domain.ProjectRecord{ID: "mer", Kind: domain.ProjectKindSingleRepo}
	ids := ladoBrowserRoleIDs()
	for id, row := range ids {
		st.sessions[id] = domain.SessionRecord{ID: id, ProjectID: "mer", ClientRequestID: row.crid}
	}
	m := New(Deps{Store: st, Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: codex}})
	m.SetLadoSetupHome(&fakeLadoHome{home: t.TempDir()})
	for _, agent := range []struct {
		name  string
		agent ports.Agent
	}{{"claude", claude}, {"codex", codex}} {
		for id, row := range ids {
			env := map[string]string{"PATH": "/bin", domain.LadoBrowserEnv: "1"}
			if err := m.applyLadoSetupHome(ctx, agent.agent, id, env); err != nil {
				t.Fatalf("%s %s: %v", agent.name, id, err)
			}
			got, has := env[domain.LadoBrowserEnv]
			if row.want && got != "1" {
				t.Errorf("%s %s: %s = %q, want 1", agent.name, id, domain.LadoBrowserEnv, got)
			}
			if !row.want && has {
				t.Errorf("%s %s: kept the inherited %s = %q", agent.name, id, domain.LadoBrowserEnv, got)
			}
		}
	}
}

// A real Codex Chat spawn of a single worker carries the mark in its launch
// environment; a plan worker's loses the one its base environment had.
func TestCodexChatSpawnCarriesTheLadoBrowserMark(t *testing.T) {
	for _, tc := range []struct {
		name, clientRequestID, want string
	}{
		{"single worker", "lado:lado-queue-1/1", "1"},
		{"designer", domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleDesigner, 1), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(domain.LadoBrowserEnv, "1")
			launcher := &baseEnvLauncher{}
			m, _, _ := newChatManager(t, launcher)
			m.SetLadoSetupHome(&fakeLadoHome{home: t.TempDir()})
			if _, _, _, err := m.Spawn(t.Context(), ports.SpawnConfig{
				ProjectID: chatTestProject, Kind: domain.KindWorker, Harness: domain.HarnessCodex,
				RequestedMode: domain.SessionModeChat, ClientRequestID: tc.clientRequestID,
				AgentConfig: ports.AgentConfig{Permissions: domain.PermissionModeAcceptEdits},
			}); err != nil {
				t.Fatalf("Spawn: %v", err)
			}
			if len(launcher.started) != 1 {
				t.Fatalf("Chat starts = %d, want 1", len(launcher.started))
			}
			if got := launcher.started[0].Env[domain.LadoBrowserEnv]; got != tc.want {
				t.Errorf("launch env %s = %q, want %q", domain.LadoBrowserEnv, got, tc.want)
			}
		})
	}
}
