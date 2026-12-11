package sessionmanager

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/skillbridge"
)

// With skill sharing on, a session LADO started gets no folder of shared
// skills, no index and no pointer in its instructions; an ordinary session in
// the same state does get them.
func TestSkillSharingLeavesLadoSessionsOut(t *testing.T) {
	m, store, _, home := newSkillBridgeManager(t, skillAgent{layout: skillbridge.AgentsLayout})
	seedSkill(t, skillbridge.UserRoots(home)[0], "mine")
	m.SetSkillSharingEnabled(func(context.Context) bool { return true })
	rec := agySession(store, domain.SessionModeChat)
	ctx := context.Background()

	check := func(clientRequestID string, want []string) {
		t.Helper()
		rec.ClientRequestID = clientRequestID
		rec.Harness = domain.HarnessAgy
		store.sessions[rec.ID] = rec
		m.agents = singleAgent{agent: skillAgent{layout: skillbridge.AgentsLayout}}
		agent, _ := m.agents.Agent(rec.Harness)
		m.syncSkills(ctx, agent, rec.ID, t.TempDir(), nil)
		if got := bridgedSkills(t, m, rec.ID); !reflect.DeepEqual(got, want) {
			t.Fatalf("client request id %q: session skill folder = %v, want %v", clientRequestID, got, want)
		}
		if got := indexedSkills(m, rec.ID); !reflect.DeepEqual(got, want) {
			t.Fatalf("client request id %q: index = %v, want %v", clientRequestID, got, want)
		}

		// An agent that takes no folder is pointed at the index instead.
		rec.Harness = domain.HarnessDroid
		store.sessions[rec.ID] = rec
		m.agents = singleAgent{agent: fakeAgent{}}
		text, err := m.buildSystemPrompt(ctx, domain.KindWorker, rec.ProjectID, rec.ID, "", false)
		if err != nil {
			t.Fatal(err)
		}
		pointer := filepath.ToSlash(skillbridge.IndexDocument(m.dataDir, string(rec.ID)))
		if has := strings.Contains(text, "## User skills") || strings.Contains(text, pointer); has != (want != nil) {
			t.Fatalf("client request id %q: prompt has the skills section = %v, want %v", clientRequestID, has, want != nil)
		}
	}

	check("", []string{"mine"})
	// What an earlier launch prepared is removed once LADO owns the session.
	check("lado:entry/1", nil)
	check("", []string{"mine"})
}
