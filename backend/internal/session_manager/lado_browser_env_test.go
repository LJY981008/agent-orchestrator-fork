package sessionmanager

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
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

// fakeBrowserSettings answers every project's LADO settings with roles, or
// with err, and counts the reads.
type fakeBrowserSettings struct {
	roles domain.LadoBrowserRoles
	err   error
	asked []domain.ProjectID
}

func (f *fakeBrowserSettings) LadoProjectSettings(_ context.Context, projectID domain.ProjectID) (domain.LadoProjectSettings, error) {
	f.asked = append(f.asked, projectID)
	return domain.LadoProjectSettings{ProjectID: projectID, BrowserRoles: f.roles}, f.err
}

// #193: a role the project turned the browser off for loses the mark on both
// agents, even one it inherited, with the settings source alone wired. No
// setting turns the browser on for a role without it, and a source that
// cannot be read leaves every start without the mark and warns.
func TestLadoBrowserMarkFollowsTheProjectSettings(t *testing.T) {
	ctx := context.Background()
	claude, codex := claudeagent.New(), fakeAgent{}
	st := newFakeStore()
	st.projects["mer"] = domain.ProjectRecord{ID: "mer", Kind: domain.ProjectKindSingleRepo}
	ids := ladoBrowserRoleIDs()
	for id, row := range ids {
		st.sessions[id] = domain.SessionRecord{ID: id, ProjectID: "mer", ClientRequestID: row.crid}
	}
	for _, tc := range []struct {
		name     string
		settings *fakeBrowserSettings // nil leaves the port out
		on       []domain.SessionID
	}{
		{"no source", nil, []domain.SessionID{"single", "part", "integration"}},
		{"all on", &fakeBrowserSettings{roles: domain.NewLadoBrowserRoles(true, true, true)}, []domain.SessionID{"single", "part", "integration"}},
		{"single off", &fakeBrowserSettings{roles: domain.NewLadoBrowserRoles(false, true, true)}, []domain.SessionID{"part", "integration"}},
		{"part off", &fakeBrowserSettings{roles: domain.NewLadoBrowserRoles(true, false, true)}, []domain.SessionID{"single", "integration"}},
		{"integration off", &fakeBrowserSettings{roles: domain.NewLadoBrowserRoles(true, true, false)}, []domain.SessionID{"single", "part"}},
		{"all off", &fakeBrowserSettings{roles: domain.NewLadoBrowserRoles(false, false, false)}, nil},
		{"unreadable", &fakeBrowserSettings{err: errors.New("database is locked")}, nil},
	} {
		for _, agent := range []struct {
			name  string
			agent ports.Agent
		}{{"claude", claude}, {"codex", codex}} {
			t.Run(tc.name+"/"+agent.name, func(t *testing.T) {
				var logs bytes.Buffer
				m := New(Deps{Store: st, Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: codex},
					Logger: slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn}))})
				if tc.settings == nil {
					m.SetLadoSetupHome(&fakeLadoHome{home: t.TempDir()})
				} else {
					tc.settings.asked = nil
					m.SetLadoBrowserSettings(tc.settings)
				}
				want := map[domain.SessionID]bool{}
				for _, id := range tc.on {
					want[id] = true
				}
				for id := range ids {
					env := map[string]string{"PATH": "/bin", domain.LadoBrowserEnv: "1"}
					if err := m.applyLadoSetupHome(ctx, agent.agent, id, env); err != nil {
						t.Fatalf("%s: %v", id, err)
					}
					if got, has := env[domain.LadoBrowserEnv]; has != want[id] || (has && got != "1") {
						t.Errorf("%s: %s = %q (present %v), want present %v", id, domain.LadoBrowserEnv, got, has, want[id])
					}
				}
				if tc.settings != nil && len(tc.settings.asked) != 3 {
					t.Errorf("read the settings %d times, want once for each role that may have the browser", len(tc.settings.asked))
				}
				warned := strings.Count(logs.String(), "browser roles")
				if unreadable := tc.settings != nil && tc.settings.err != nil; (unreadable && warned != 3) || (!unreadable && warned != 0) {
					t.Errorf("%d browser role warnings, logs:\n%s", warned, logs.String())
				}
			})
		}
	}
}

// A real Codex Chat spawn of a single worker carries the mark in its launch
// environment; a plan worker's loses the one its base environment had.
func TestCodexChatSpawnCarriesTheLadoBrowserMark(t *testing.T) {
	for _, tc := range []struct {
		name, clientRequestID, want string
		roles                       domain.LadoBrowserRoles
	}{
		{"single worker", "lado:lado-queue-1/1", "1", domain.LadoBrowserRoles{}},
		{"single worker of a project with it off", "lado:lado-queue-1/1", "", domain.NewLadoBrowserRoles(false, true, true)},
		{"designer", domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleDesigner, 1), "", domain.LadoBrowserRoles{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(domain.LadoBrowserEnv, "1")
			launcher := &baseEnvLauncher{}
			m, _, _ := newChatManager(t, launcher)
			m.SetLadoSetupHome(&fakeLadoHome{home: t.TempDir()})
			m.SetLadoBrowserSettings(&fakeBrowserSettings{roles: tc.roles})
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
