package sessionmanager

import (
	"context"
	"testing"

	claudeagent "github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/claudecode"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// Issue #187: every LADO worker's Claude Code launch turns auto memory and
// the claude.ai connectors off and carries the LADO session mark; the
// orchestrator, a human's session and an automation lose a mark the
// project's environment set and keep the developer's other two values.
func TestLadoWorkersGetTheContextEnv(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	st := newFakeStore()
	workers := map[domain.SessionID]string{
		"design":      domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleDesigner, 1),
		"critique":    domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleCritic, 1),
		"execution":   domain.LadoClientRequestID("lado-queue-1", 1),
		"part":        domain.LadoRunClientRequestID(domain.LadoRunRequest{Entry: "lado-queue-1", Role: domain.LadoRolePart, Part: "back", Attempt: 1}),
		"integration": domain.LadoRunClientRequestID(domain.LadoRunRequest{Entry: "lado-queue-1", Role: domain.LadoRoleIntegration, Attempt: 1}),
		"resolve":     domain.LadoResolveClientRequestID("lado-queue-1", 1),
		"gardener":    domain.LadoGardenerClientRequestID("mer", "run-1", 1),
		"judge":       domain.LadoJudgeClientRequestID("check-1", 1),
	}
	others := map[domain.SessionID]string{
		"orchestrator": "",
		"human":        "web-1234",
		"automation":   "automation:abc/1",
	}
	for id, req := range workers {
		st.sessions[id] = domain.SessionRecord{ID: id, ProjectID: "mer", ClientRequestID: req}
	}
	for id, req := range others {
		st.sessions[id] = domain.SessionRecord{ID: id, ProjectID: "mer", ClientRequestID: req}
	}
	m := New(Deps{Store: st, Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: fakeAgent{}}})
	m.SetLadoSetupHome(&fakeLadoHome{home: t.TempDir()})
	launch := func(id domain.SessionID) map[string]string {
		t.Helper()
		env := map[string]string{
			"PATH":                            "/bin",
			domain.LadoSessionEnv:             "1",
			"CLAUDE_CODE_DISABLE_AUTO_MEMORY": "0",
			"ENABLE_CLAUDEAI_MCP_SERVERS":     "true",
		}
		if err := m.applyLadoSetupHome(ctx, claude, id, env); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		return env
	}
	for id := range workers {
		env := launch(id)
		for key, want := range domain.LadoWorkerContextLaunchEnv() {
			if env[key] != want {
				t.Errorf("%s: %s = %q, want %q", id, key, env[key], want)
			}
		}
	}
	for id := range others {
		env := launch(id)
		if v, ok := env[domain.LadoSessionEnv]; ok {
			t.Errorf("%s: %s = %q, want it gone", id, domain.LadoSessionEnv, v)
		}
		if env["CLAUDE_CODE_DISABLE_AUTO_MEMORY"] != "0" || env["ENABLE_CLAUDEAI_MCP_SERVERS"] != "true" {
			t.Errorf("%s: the developer's values changed: %v", id, env)
		}
	}
}
