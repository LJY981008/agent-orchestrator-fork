package sessionmanager

import (
	"context"
	"maps"
	"testing"

	claudeagent "github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/claudecode"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// A completion judge's launch is marked as a read-only session and as a
// judge, and loses an inherited gardener mark, on Claude Code, on Codex and in
// the Chat base environment. Every other session loses an inherited judge
// mark, so the hook never takes a judge's path for it (#122).
func TestLadoCompletionJudgeIsMarked(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	codex := fakeAgent{}
	st := newFakeStore()
	judgeID := domain.LadoJudgeClientRequestID("lado-completion-abc", 2)
	st.sessions["judge-1"] = domain.SessionRecord{ID: "judge-1", ProjectID: "mer", ClientRequestID: judgeID}
	st.sessions["garden-1"] = domain.SessionRecord{ID: "garden-1", ProjectID: "mer", ClientRequestID: domain.LadoGardenerClientRequestID("mer", "run-1", 1)}
	st.sessions["plan-1"] = domain.SessionRecord{ID: "plan-1", ProjectID: "mer", ClientRequestID: domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleCritic, 1)}
	st.sessions["s-1"] = domain.SessionRecord{ID: "s-1", ProjectID: "mer", ClientRequestID: "lado:lado-queue-1/1"}
	st.sessions["other-1"] = domain.SessionRecord{ID: "other-1", ProjectID: "mer"}
	st.sessions["fake-1"] = domain.SessionRecord{ID: "fake-1", ProjectID: "mer", ClientRequestID: "lado:judge/lado-completion-abc"}
	m := New(Deps{Store: st, Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: codex}})
	m.SetLadoSetupHome(&fakeLadoHome{home: t.TempDir()})

	// want: plan worker, judge and gardener marks.
	want := map[domain.SessionID][3]string{
		"judge-1":  {"1", "1", ""},
		"garden-1": {"1", "", "1"},
		"plan-1":   {"1", "", ""},
		"s-1":      {"", "", ""},
		"other-1":  {"", "", ""},
		"fake-1":   {"", "", ""},
	}
	for id, marks := range want {
		inherited := map[string]string{"PATH": "/bin", domain.LadoCompletionJudgeEnv: "1"}
		if id == "judge-1" {
			inherited = map[string]string{"PATH": "/bin", domain.LadoKnowledgeGardenerEnv: "1"}
		}
		claudeEnv := maps.Clone(inherited)
		if err := m.applyLadoSetupHome(ctx, claude, id, claudeEnv); err != nil {
			t.Fatalf("%s claude: %v", id, err)
		}
		codexEnv := maps.Clone(inherited)
		if err := m.applyLadoSetupHome(ctx, codex, id, codexEnv); err != nil {
			t.Fatalf("%s codex: %v", id, err)
		}
		chatEnv := maps.Clone(inherited)
		if _, err := m.chatMCPServers(ctx, st.sessions[id], domain.HarnessCodex, "", chatEnv); err != nil {
			t.Fatalf("%s chat servers: %v", id, err)
		}
		for name, env := range map[string]map[string]string{"claude": claudeEnv, "codex": codexEnv, "chat": chatEnv} {
			got := [3]string{env[domain.LadoPlanWorkerEnv], env[domain.LadoCompletionJudgeEnv], env[domain.LadoKnowledgeGardenerEnv]}
			if got != marks {
				t.Errorf("%s %s: plan worker, judge, gardener marks = %q, want %q", id, name, got, marks)
			}
		}
	}
}

// A judge mark set in another case is still the judge's key: the session
// manager replaces it, and drops it for another session, whatever its case
// on a case-insensitive environment.
func TestMarkLadoReadOnlyEnvDropsJudgeMarkOfOtherSessions(t *testing.T) {
	env := map[string]string{domain.LadoCompletionJudgeEnv: "1"}
	markLadoReadOnlyEnv(domain.SessionRecord{ID: "s-1", ClientRequestID: "lado:lado-queue-1/1"}, env)
	if _, ok := env[domain.LadoCompletionJudgeEnv]; ok {
		t.Fatalf("an execution worker kept the judge mark: %v", env)
	}
	markLadoReadOnlyEnv(domain.SessionRecord{ID: "s-2"}, nil) // no environment: nothing to do
}
