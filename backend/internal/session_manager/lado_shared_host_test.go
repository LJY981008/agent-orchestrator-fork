package sessionmanager

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	claudeagent "github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/claudecode"
	"github.com/aoagents/agent-orchestrator/backend/internal/adapters/chatdriver/processenv"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// perSessionLadoHome gives each session its own home, as LADO's homes do.
type perSessionLadoHome struct{ root string }

func (perSessionLadoHome) OwnsHome(string) bool { return false }

func (h perSessionLadoHome) PrepareClaudeHome(_ context.Context, in ports.LadoSetupHomeInput) (map[string]string, error) {
	return map[string]string{
		"CLAUDE_CONFIG_DIR":               filepath.Join(h.root, string(in.SessionID), "claude"),
		"CLAUDE_SECURESTORAGE_CONFIG_DIR": "/login",
	}, nil
}

// Upstream's shared Claude host keys its pool by the environment left after
// processenv.SplitSession and gives the rest to each chat (#214). What LADO
// sets for a launch must stay in the first part: the process then runs with
// it, and two LADO sessions never land in one pool.
func TestLadoLaunchEnvStaysInTheSharedHostKey(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	st := newFakeStore()
	st.sessions["w-1"] = domain.SessionRecord{ID: "w-1", ProjectID: "mer", ClientRequestID: "lado:lado-queue-1/1"}
	st.sessions["w-2"] = domain.SessionRecord{ID: "w-2", ProjectID: "mer", ClientRequestID: "lado:lado-queue-2/1"}
	st.sessions["plan-1"] = domain.SessionRecord{ID: "plan-1", ProjectID: "mer", ClientRequestID: domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleCritic, 1)}
	m := New(Deps{Store: st, Agents: testAgentRegistry{domain.HarnessClaudeCode: claude}})
	m.SetLadoSetupHome(perSessionLadoHome{root: "/state/lado/homes"})

	common := map[domain.SessionID][]string{}
	for id := range st.sessions {
		env := map[string]string{"PATH": "/bin", "AO_SESSION_ID": string(id)}
		if err := m.applyLadoSetupHome(ctx, claude, id, env); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		entries := make([]string, 0, len(env))
		for key, value := range env {
			entries = append(entries, key+"="+value)
		}
		slices.Sort(entries)
		shared, session := processenv.SplitSession(entries)
		if len(session) != 1 || session["AO_SESSION_ID"] != string(id) {
			t.Errorf("%s: %v left the pool key, want only the session id", id, session)
		}
		if !slices.Contains(shared, "CLAUDE_CONFIG_DIR=/state/lado/homes/"+string(id)+"/claude") {
			t.Errorf("%s: the pool key %v misses the session's home", id, shared)
		}
		common[id] = shared
	}
	if !slices.Contains(common["plan-1"], domain.LadoPlanWorkerEnv+"=1") {
		t.Errorf("the pool key %v misses the read-only mark", common["plan-1"])
	}
	if slices.Equal(common["w-1"], common["w-2"]) {
		t.Error("two LADO workers would share one Claude host")
	}
}
