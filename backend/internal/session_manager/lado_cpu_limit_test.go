package sessionmanager

import (
	"context"
	"errors"
	"runtime"
	"testing"

	claudeagent "github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/claudecode"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// cpuLimitSource answers the worker CPU cap and counts its reads.
type cpuLimitSource struct {
	limit int
	err   error
	calls int
}

func (s *cpuLimitSource) get(context.Context) (int, error) {
	s.calls++
	return s.limit, s.err
}

// stubDaemonEnv makes the daemon's own environment, which a launch inherits,
// hold exactly vars for the test, with an empty GRADLE_USER_HOME unless vars
// sets one, so no test reads the user's ~/.gradle.
func stubDaemonEnv(t *testing.T, vars map[string]string) {
	t.Helper()
	old := ladoDaemonGetenv
	t.Cleanup(func() { ladoDaemonGetenv = old })
	gradleHome := t.TempDir()
	ladoDaemonGetenv = func(key string) string {
		if value, ok := vars[key]; ok || key != ladoGradleUserHomeEnv {
			return value
		}
		return gradleHome
	}
}

// ladoGradleDaemonOpts is what a capped worker's GRADLE_OPTS gains after
// workers.max (issue #264): its own registry and the idle timeout.
func ladoGradleDaemonOpts(t *testing.T, dataDir, session string) string {
	t.Helper()
	registry, ok := ladoGradleRegistryOption(dataDir, session, runtime.GOOS)
	if !ok {
		t.Fatalf("registry option for %q refused", dataDir)
	}
	return " " + registry + " -D" + ladoGradleIdleProperty + "=" + ladoGradleIdleTimeout
}

// ladoCPULimitRoles are the sessions whose launch must or must not carry
// AO_LADO_CPU_LIMIT (issue #257): every execution worker does; plan, review
// and check sessions, an orchestrator, an automation and a person's session
// never do.
func ladoCPULimitRoles() map[string]struct {
	rec    domain.SessionRecord
	capped bool
} {
	type role = struct {
		rec    domain.SessionRecord
		capped bool
	}
	roles := map[string]role{
		"orchestrator": {domain.SessionRecord{ProjectID: "mer", Kind: domain.KindOrchestrator}, false},
		"automation":   {domain.SessionRecord{ProjectID: "mer", Kind: domain.KindWorker, ClientRequestID: "automation:nightly/1"}, false},
	}
	for name, r := range ladoRoutineRoles() {
		roles[name] = role{domain.SessionRecord{ProjectID: "mer", Kind: domain.KindWorker, ClientRequestID: r.clientRequestID}, r.worker}
	}
	return roles
}

// wantLadoCPULimit checks env's mark and tool limits: limit cores for a
// capped session, with gradle after workers.max, none of them for any other.
func wantLadoCPULimit(t *testing.T, name string, env map[string]string, capped bool, limit, gradle string) {
	t.Helper()
	for key, want := range map[string]string{
		domain.LadoCPULimitEnv: limit,
		ladoGradleOptsEnv:      ladoGradleWorkersMax + limit + gradle,
		ladoGoMaxProcsEnv:      limit,
	} {
		got, ok := env[key]
		if capped && got != want {
			t.Fatalf("%s: %s = %q, want %q", name, key, got, want)
		}
		if !capped && ok {
			t.Fatalf("%s: %s = %q, want unset", name, key, got)
		}
	}
}

// Every execution worker's launch is capped, for Claude Code, Codex and any
// other agent; every other session loses the mark its project's environment
// sets and gets no tool limits.
func TestLadoCPULimitCapsExecutionWorkersOnly(t *testing.T) {
	ctx := context.Background()
	stubDaemonEnv(t, nil)
	claude := claudeagent.New()
	codex := fakeAgent{}
	other := &recordingAgent{}
	roles := ladoCPULimitRoles()
	if len(roles) < 12 {
		t.Fatalf("roles = %d, want execution, plan, review, check, orchestrator and plain sessions", len(roles))
	}
	for _, agent := range []ports.Agent{claude, codex, other} {
		st := newFakeStore()
		st.projects["mer"] = domain.ProjectRecord{ID: "mer", Kind: domain.ProjectKindSingleRepo}
		for name, role := range roles {
			rec := role.rec
			rec.ID = domain.SessionID(name)
			st.sessions[rec.ID] = rec
		}
		dataDir := t.TempDir()
		m := New(Deps{Store: st, DataDir: dataDir, Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: codex}})
		m.SetLadoCPULimit((&cpuLimitSource{limit: 2}).get)
		for name, role := range roles {
			env := map[string]string{"PATH": "/bin", domain.LadoCPULimitEnv: "9"}
			if err := m.applyLadoSetupHome(ctx, agent, domain.SessionID(name), env); err != nil {
				t.Fatalf("%T %s: %v", agent, name, err)
			}
			wantLadoCPULimit(t, name, env, role.capped, "2", ladoGradleDaemonOpts(t, dataDir, name))
		}
	}
}

// The cap turned off, a cap or record that cannot be read and a daemon
// without the wiring all start the worker uncapped, and the start goes on.
func TestLadoCPULimitLeavesTheWorkerUncapped(t *testing.T) {
	ctx := context.Background()
	stubDaemonEnv(t, nil)
	claude := claudeagent.New()
	for _, tc := range []struct {
		name string
		src  *cpuLimitSource
		id   domain.SessionID
	}{
		{"turned off", &cpuLimitSource{limit: 0}, "s-1"},
		{"negative", &cpuLimitSource{limit: domain.LadoHeavyAuto}, "s-1"},
		{"unreadable setting", &cpuLimitSource{limit: 2, err: errors.New("disk gone")}, "s-1"},
		{"unreadable record", &cpuLimitSource{limit: 2}, "missing"},
		{"no source", nil, "s-1"},
	} {
		st := newFakeStore()
		st.sessions["s-1"] = domain.SessionRecord{ID: "s-1", ProjectID: "mer", ClientRequestID: "lado:lado-queue-1/1"}
		m := New(Deps{Store: st, DataDir: t.TempDir(), Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: fakeAgent{}}})
		if tc.src != nil {
			m.SetLadoCPULimit(tc.src.get)
		}
		env := map[string]string{"PATH": "/bin", domain.LadoCPULimitEnv: "2"}
		if err := m.applyLadoSetupHome(ctx, claude, tc.id, env); err != nil {
			t.Fatalf("%s: the start failed: %v", tc.name, err)
		}
		wantLadoCPULimit(t, tc.name, env, false, "", "")
		if tc.name == "unreadable record" && tc.src.calls != 0 {
			t.Fatalf("%s: cap read %d times, want none", tc.name, tc.src.calls)
		}
	}
}

// A cap above the most the setting allows is held to it.
func TestLadoCPULimitHoldsTheMark(t *testing.T) {
	stubDaemonEnv(t, nil)
	st := newFakeStore()
	st.sessions["s-1"] = domain.SessionRecord{ID: "s-1", ProjectID: "mer", ClientRequestID: "lado:lado-queue-1/integration/1"}
	m := New(Deps{Store: st, DataDir: t.TempDir()})
	m.SetLadoCPULimit((&cpuLimitSource{limit: 500}).get)
	env := map[string]string{}
	m.applyLadoCPULimitEnv(context.Background(), "s-1", env)
	wantLadoCPULimit(t, "s-1", env, true, "64", "")
}

// The project's and the daemon's own tool settings are kept: GRADLE_OPTS
// gets the option appended unless a smaller one is already last, GOMAXPROCS
// is lowered only when it is larger, and GOFLAGS is never touched.
func TestLadoCPULimitKeepsTheProjectsToolSettings(t *testing.T) {
	for _, tc := range []struct {
		name            string
		env, daemon     map[string]string
		caseInsensitive bool
		want            map[string]string
	}{
		{
			name: "project values",
			env:  map[string]string{"GRADLE_OPTS": "-Xmx2g", "GOMAXPROCS": "16", "GOFLAGS": "-p=8 -mod=mod"},
			want: map[string]string{"GRADLE_OPTS": "-Xmx2g -Dorg.gradle.workers.max=2", "GOMAXPROCS": "2", "GOFLAGS": "-p=8 -mod=mod"},
		},
		{
			name: "smaller values",
			env:  map[string]string{"GRADLE_OPTS": "-Dorg.gradle.workers.max=1 -Xmx2g", "GOMAXPROCS": "1"},
			want: map[string]string{"GRADLE_OPTS": "-Dorg.gradle.workers.max=1 -Xmx2g", "GOMAXPROCS": "1"},
		},
		{
			name: "a larger workers.max last",
			env:  map[string]string{"GRADLE_OPTS": "-Dorg.gradle.workers.max=1 -Dorg.gradle.workers.max=8", "GOMAXPROCS": "abc"},
			want: map[string]string{"GRADLE_OPTS": "-Dorg.gradle.workers.max=1 -Dorg.gradle.workers.max=8 -Dorg.gradle.workers.max=2", "GOMAXPROCS": "abc"},
		},
		{
			name:   "the daemon's values",
			env:    map[string]string{},
			daemon: map[string]string{"GRADLE_OPTS": "-Xmx1g", "GOMAXPROCS": "1", "GOFLAGS": "-p=8"},
			want:   map[string]string{"GRADLE_OPTS": "-Xmx1g -Dorg.gradle.workers.max=2"},
		},
		{
			name:   "the project's value over the daemon's",
			env:    map[string]string{"GRADLE_OPTS": "-Xmx2g"},
			daemon: map[string]string{"GRADLE_OPTS": "-Dorg.gradle.workers.max=1", "GOMAXPROCS": "32"},
			want:   map[string]string{"GRADLE_OPTS": "-Xmx2g -Dorg.gradle.workers.max=2", "GOMAXPROCS": "2"},
		},
		{
			name:            "keys in another case on Windows",
			env:             map[string]string{"Gradle_Opts": "-Xmx2g", "GoMaxProcs": "8"},
			caseInsensitive: true,
			want:            map[string]string{"GRADLE_OPTS": "-Xmx2g -Dorg.gradle.workers.max=2", "GOMAXPROCS": "2"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stubDaemonEnv(t, tc.daemon)
			applyLadoToolLimits(tc.env, 2, tc.caseInsensitive)
			if len(tc.env) != len(tc.want) {
				t.Fatalf("env = %v, want %v", tc.env, tc.want)
			}
			for key, want := range tc.want {
				if got := tc.env[key]; got != want {
					t.Fatalf("%s = %q, want %q (env %v)", key, got, want, tc.env)
				}
			}
		})
	}
}

// A Chat and a terminal spawn both reach the cap: an execution worker starts
// capped over its project's mark, a plain session loses the project's mark
// and keeps its project's tool settings as they are.
func TestLadoCPULimitReachesChatAndTerminalSpawns(t *testing.T) {
	ctx := context.Background()
	stubDaemonEnv(t, nil)
	for _, mode := range []domain.SessionMode{domain.SessionModeChat, domain.SessionModeTUI} {
		for _, tc := range []struct {
			name   string
			crid   string
			capped bool
		}{
			{"worker", "lado:lado-queue-1/1", true},
			{"plain", "", false},
		} {
			t.Run(string(mode)+"/"+tc.name, func(t *testing.T) {
				launcher := &recordingLauncher{}
				m, st, rt := newChatManager(t, launcher)
				project := st.projects[string(chatTestProject)]
				project.Config.Env = map[string]string{domain.LadoCPULimitEnv: "9", "GRADLE_OPTS": "-Xmx2g", "GOFLAGS": "-p=8"}
				st.projects[string(chatTestProject)] = project
				m.SetLadoCPULimit((&cpuLimitSource{limit: 3}).get)
				rec, _, _, err := m.Spawn(ctx, ports.SpawnConfig{
					ProjectID: chatTestProject, Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode,
					RequestedMode: mode, ClientRequestID: tc.crid,
				})
				if err != nil {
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
				got, ok := env[domain.LadoCPULimitEnv]
				if tc.capped && got != "3" {
					t.Fatalf("%s = %q, want 3", domain.LadoCPULimitEnv, got)
				}
				if !tc.capped && ok {
					t.Fatalf("%s = %q, want unset", domain.LadoCPULimitEnv, got)
				}
				wantOpts := "-Xmx2g"
				if tc.capped {
					wantOpts = "-Xmx2g -Dorg.gradle.workers.max=3" + ladoGradleDaemonOpts(t, m.dataDir, string(rec.ID))
				}
				if env["GRADLE_OPTS"] != wantOpts || env["GOFLAGS"] != "-p=8" {
					t.Fatalf("GRADLE_OPTS = %q, GOFLAGS = %q, want %q and the project's -p=8", env["GRADLE_OPTS"], env["GOFLAGS"], wantOpts)
				}
			})
		}
	}
}
