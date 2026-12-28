package sessionmanager

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	claudeagent "github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/claudecode"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// A LADO worker that runs this package's tests carries the turn and cap marks
// (issue #257); none of them may reach the tests' own launches.
func init() {
	for _, name := range []string{domain.LadoHeavyEnv, domain.LadoHeavyTurnEnv, domain.LadoCPULimitEnv} {
		_ = os.Unsetenv(name)
	}
}

type heavySource struct {
	commands []string
	err      error
	calls    []domain.SessionID
}

func (s *heavySource) get(_ context.Context, rec domain.SessionRecord) ([]string, error) {
	s.calls = append(s.calls, rec.ID)
	return s.commands, s.err
}

// Every role's launch, Claude Code and Codex alike: an execution worker gets
// its plan's test commands as a JSON array, every other session loses the
// marks a project's environment sets, and nobody keeps AO_LADO_HEAVY_TURN.
func TestLadoHeavyMarksExecutionWorkersOnly(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	codex := fakeAgent{}
	plan := []string{"cd backend && go build ./...", "npm run lint"}
	for _, agent := range []ports.Agent{claude, codex} {
		st := newFakeStore()
		st.projects["mer"] = domain.ProjectRecord{ID: "mer", Kind: domain.ProjectKindSingleRepo}
		for name, role := range ladoRoutineRoles() {
			st.sessions[domain.SessionID(name)] = domain.SessionRecord{ID: domain.SessionID(name), ProjectID: "mer", ClientRequestID: role.clientRequestID}
		}
		m := New(Deps{Store: st, DataDir: t.TempDir(), Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: codex}})
		m.SetLadoSetupHome(&fakeLadoHome{home: t.TempDir()})
		src := &heavySource{commands: plan}
		m.SetLadoHeavy(src.get)
		for name, role := range ladoRoutineRoles() {
			env := map[string]string{"PATH": "/bin", domain.LadoHeavyEnv: `["inherited"]`, domain.LadoHeavyTurnEnv: "1"}
			if err := m.applyLadoSetupHome(ctx, agent, domain.SessionID(name), env); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if got, ok := env[domain.LadoHeavyTurnEnv]; ok {
				t.Fatalf("%s: %s = %q, want unset", name, domain.LadoHeavyTurnEnv, got)
			}
			value, ok := env[domain.LadoHeavyEnv]
			if !role.worker {
				if ok {
					t.Fatalf("%s: %s = %q, want unset", name, domain.LadoHeavyEnv, value)
				}
				continue
			}
			var got []string
			if err := json.Unmarshal([]byte(value), &got); err != nil || !slices.Equal(got, plan) {
				t.Fatalf("%s: %s = %q (%v), want %q", name, domain.LadoHeavyEnv, value, err, plan)
			}
		}
	}
}

// A plan without commands, one that cannot be read and one above the size cap
// still mark the worker, with an empty array; a daemon without a source marks
// nobody.
func TestLadoHeavyFallsBackToAnEmptyList(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	huge := []string{strings.Repeat("x", domain.LadoHeavyEnvMaxBytes)}
	for _, tc := range []struct {
		name string
		src  *heavySource
		want string
	}{
		{"no plan", &heavySource{}, "[]"},
		{"unreadable", &heavySource{err: errors.New("disk gone")}, "[]"},
		{"too long", &heavySource{commands: huge}, "[]"},
		{"no source", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := newFakeStore()
			st.projects["mer"] = domain.ProjectRecord{ID: "mer", Kind: domain.ProjectKindSingleRepo}
			st.sessions["w"] = domain.SessionRecord{ID: "w", ProjectID: "mer", ClientRequestID: "lado:lado-queue-1/1"}
			m := New(Deps{Store: st, DataDir: t.TempDir(), Agents: testAgentRegistry{domain.HarnessClaudeCode: claude}})
			m.SetLadoSetupHome(&fakeLadoHome{home: t.TempDir()})
			if tc.src != nil {
				m.SetLadoHeavy(tc.src.get)
			}
			env := map[string]string{"PATH": "/bin", domain.LadoHeavyEnv: `["inherited"]`}
			if err := m.applyLadoSetupHome(ctx, claude, "w", env); err != nil {
				t.Fatal(err)
			}
			got, ok := env[domain.LadoHeavyEnv]
			if tc.want == "" {
				if ok {
					t.Fatalf("%s = %q, want unset", domain.LadoHeavyEnv, got)
				}
				return
			}
			if got != tc.want {
				t.Fatalf("%s = %q, want %q", domain.LadoHeavyEnv, got, tc.want)
			}
		})
	}
}

// A Chat and a terminal spawn both reach the mark: an execution worker gets
// its plan's commands over its project's value, a plain session loses it.
func TestLadoHeavyReachesChatAndTerminalSpawns(t *testing.T) {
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
				project.Config.Env = map[string]string{domain.LadoHeavyEnv: `["inherited"]`, domain.LadoHeavyTurnEnv: "1"}
				st.projects[string(chatTestProject)] = project
				m.SetLadoHeavy((&heavySource{commands: []string{"go test ./..."}}).get)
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
				}
				if got, ok := env[domain.LadoHeavyTurnEnv]; ok {
					t.Fatalf("%s = %q, want unset", domain.LadoHeavyTurnEnv, got)
				}
				got, ok := env[domain.LadoHeavyEnv]
				if tc.marked && got != `["go test ./..."]` {
					t.Fatalf("%s = %q, want the plan's commands", domain.LadoHeavyEnv, got)
				}
				if !tc.marked && ok {
					t.Fatalf("%s = %q, want unset", domain.LadoHeavyEnv, got)
				}
			})
		}
	}
}
