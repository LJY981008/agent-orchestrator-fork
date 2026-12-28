package sessionmanager

import (
	"context"
	"errors"
	"testing"

	claudeagent "github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/claudecode"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// prioritySource answers the worker priority setting and counts its reads.
type prioritySource struct {
	on    bool
	err   error
	calls int
}

func (s *prioritySource) get(context.Context) (bool, error) {
	s.calls++
	return s.on, s.err
}

// ladoPriorityRoles are the sessions whose launch must or must not carry
// AO_LADO_LOW_PRIORITY (issue #248): every session LADO starts does; an
// orchestrator, an automation and a person's session never do.
func ladoPriorityRoles() map[string]struct {
	rec    domain.SessionRecord
	marked bool
} {
	type role = struct {
		rec    domain.SessionRecord
		marked bool
	}
	worker := func(crid string) role {
		return role{domain.SessionRecord{ProjectID: "mer", Kind: domain.KindWorker, ClientRequestID: crid}, true}
	}
	roles := map[string]role{
		"orchestrator": {domain.SessionRecord{ProjectID: "mer", Kind: domain.KindOrchestrator}, false},
		"automation":   {domain.SessionRecord{ProjectID: "mer", Kind: domain.KindWorker, ClientRequestID: "automation:nightly/1"}, false},
		"plain":        {domain.SessionRecord{ProjectID: "mer", Kind: domain.KindWorker}, false},
		"other":        {domain.SessionRecord{ProjectID: "mer", Kind: domain.KindWorker, ClientRequestID: "client-7"}, false},
	}
	for name, r := range ladoRoutineRoles() {
		if r.clientRequestID != "" && r.clientRequestID != "client-7" {
			roles[name] = worker(r.clientRequestID)
		}
	}
	return roles
}

// Every LADO session's launch is marked, for Claude Code, Codex and any other
// agent; every other session loses the mark its project's environment sets.
func TestApplyLadoSetupHomeMarksEveryLadoSessionForLowPriority(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	codex := fakeAgent{}
	other := &recordingAgent{}
	roles := ladoPriorityRoles()
	if len(roles) < 12 {
		t.Fatalf("roles = %d, want plan, execution, part, merge, integration, review, judge, gardener and analyst sessions", len(roles))
	}
	for _, agent := range []ports.Agent{claude, codex, other} {
		st := newFakeStore()
		st.projects["mer"] = domain.ProjectRecord{ID: "mer", Kind: domain.ProjectKindSingleRepo}
		for name, role := range roles {
			rec := role.rec
			rec.ID = domain.SessionID(name)
			st.sessions[rec.ID] = rec
		}
		m := New(Deps{Store: st, DataDir: t.TempDir(), Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: codex}})
		src := &prioritySource{on: true}
		m.SetLadoLowPriority(src.get)
		for name, role := range roles {
			env := map[string]string{"PATH": "/bin", domain.LadoLowPriorityEnv: "1"}
			if err := m.applyLadoSetupHome(ctx, agent, domain.SessionID(name), env); err != nil {
				t.Fatalf("%T %s: %v", agent, name, err)
			}
			got, ok := env[domain.LadoLowPriorityEnv]
			if role.marked && got != domain.LadoLowPriorityOn {
				t.Fatalf("%T %s: %s = %q, want %q", agent, name, domain.LadoLowPriorityEnv, got, domain.LadoLowPriorityOn)
			}
			if !role.marked && ok {
				t.Fatalf("%T %s: %s = %q, want unset", agent, name, domain.LadoLowPriorityEnv, got)
			}
		}
	}
}

// The setting turned off, a setting or record that cannot be read and a
// daemon without the wiring all start the worker unmarked, and the start
// goes on.
func TestApplyLadoSetupHomeLeavesTheWorkerAtNormalPriority(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	for _, tc := range []struct {
		name string
		src  *prioritySource
		id   domain.SessionID
	}{
		{"turned off", &prioritySource{on: false}, "s-1"},
		{"unreadable setting", &prioritySource{on: true, err: errors.New("disk gone")}, "s-1"},
		{"unreadable record", &prioritySource{on: true}, "missing"},
		{"no source", nil, "s-1"},
	} {
		st := newFakeStore()
		st.sessions["s-1"] = domain.SessionRecord{ID: "s-1", ProjectID: "mer", ClientRequestID: "lado:lado-queue-1/1"}
		m := New(Deps{Store: st, DataDir: t.TempDir(), Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: fakeAgent{}}})
		if tc.src != nil {
			m.SetLadoLowPriority(tc.src.get)
		}
		env := map[string]string{"PATH": "/bin", domain.LadoLowPriorityEnv: "1"}
		if err := m.applyLadoSetupHome(ctx, claude, tc.id, env); err != nil {
			t.Fatalf("%s: the start failed: %v", tc.name, err)
		}
		if got, ok := env[domain.LadoLowPriorityEnv]; ok {
			t.Fatalf("%s: %s = %q, want unset", tc.name, domain.LadoLowPriorityEnv, got)
		}
		if tc.name == "unreadable record" && tc.src.calls != 0 {
			t.Fatalf("%s: setting read %d times, want none", tc.name, tc.src.calls)
		}
	}
}

// A Chat and a terminal spawn both reach the mark: an execution worker
// starts marked over its project's value, a plain session loses the
// project's value.
func TestLadoLowPriorityReachesChatAndTerminalSpawns(t *testing.T) {
	ctx := context.Background()
	for _, mode := range []domain.SessionMode{domain.SessionModeChat, domain.SessionModeTUI} {
		for _, tc := range []struct {
			name   string
			crid   string
			marked bool
		}{
			{"worker", "lado:lado-queue-1/1", true},
			{"plain", "", false},
		} {
			t.Run(string(mode)+"/"+tc.name, func(t *testing.T) {
				launcher := &recordingLauncher{}
				m, st, rt := newChatManager(t, launcher)
				project := st.projects[string(chatTestProject)]
				project.Config.Env = map[string]string{domain.LadoLowPriorityEnv: "1"}
				st.projects[string(chatTestProject)] = project
				m.SetLadoLowPriority((&prioritySource{on: true}).get)
				if _, _, _, err := m.Spawn(ctx, ports.SpawnConfig{
					ProjectID: chatTestProject, Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode,
					RequestedMode: mode, ClientRequestID: tc.crid,
				}); err != nil {
					t.Fatalf("Spawn: %v", err)
				}
				env := rt.lastCfg.Env
				if mode == domain.SessionModeChat {
					if len(launcher.started) != 1 {
						t.Fatalf("Chat starts = %d, want 1", len(launcher.started))
					}
					env = launcher.started[0].Env
				} else if rt.created != 1 {
					t.Fatalf("terminal starts = %d, want 1", rt.created)
				}
				got, ok := env[domain.LadoLowPriorityEnv]
				if tc.marked && got != domain.LadoLowPriorityOn {
					t.Fatalf("%s = %q, want %q", domain.LadoLowPriorityEnv, got, domain.LadoLowPriorityOn)
				}
				if !tc.marked && ok {
					t.Fatalf("%s = %q, want unset", domain.LadoLowPriorityEnv, got)
				}
			})
		}
	}
}
