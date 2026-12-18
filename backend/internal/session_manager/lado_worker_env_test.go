package sessionmanager

import (
	"context"
	"errors"
	"slices"
	"testing"

	claudeagent "github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/claudecode"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ladoroutine"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// Every LADO execution worker's Claude Code launch is marked for the push
// guard, with its project's base branch; a plan worker's and another
// session's are not, even when the project's environment sets the marks.
func TestApplyLadoSetupHomeMarksExecutionWorkers(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	st := newFakeStore()
	st.projects["mer"] = domain.ProjectRecord{ID: "mer", Kind: domain.ProjectKindSingleRepo, Config: domain.ProjectConfig{DefaultBranch: "trunk"}}
	const entry = domain.LadoQueueEntryID("lado-queue-1")
	ids := map[domain.SessionID]string{
		"single":      "lado:lado-queue-1/1",
		"part":        "lado:lado-queue-1/scm/1",
		"merge":       "lado:lado-queue-1/merge-scm/1",
		"integration": "lado:lado-queue-1/integration/1",
		"plan":        domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleCritic, 1),
		"plain":       "",
		"other":       "client-7",
	}
	// The literal ids are the ones LADO's dispatcher makes.
	for id, want := range map[domain.SessionID]string{
		"single":      domain.LadoClientRequestID(entry, 1),
		"part":        domain.LadoRunClientRequestID(domain.LadoRunRequest{Entry: entry, Role: domain.LadoRolePart, Part: "scm", Attempt: 1}),
		"merge":       domain.LadoRunClientRequestID(domain.LadoRunRequest{Entry: entry, Role: domain.LadoRoleMerge, Part: "scm", Attempt: 1}),
		"integration": domain.LadoRunClientRequestID(domain.LadoRunRequest{Entry: entry, Role: domain.LadoRoleIntegration, Attempt: 1}),
	} {
		if ids[id] != want {
			t.Fatalf("%s: id %q, the dispatcher makes %q", id, ids[id], want)
		}
	}
	for id, crid := range ids {
		st.sessions[id] = domain.SessionRecord{ID: id, ProjectID: "mer", ClientRequestID: crid}
	}
	m := New(Deps{Store: st, Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: fakeAgent{}}})
	m.SetLadoSetupHome(&fakeLadoHome{home: t.TempDir()})
	for id := range ids {
		env := map[string]string{"PATH": "/bin", domain.LadoWorkerEnv: "1", domain.LadoBaseBranchesEnv: "x"}
		if err := m.applyLadoSetupHome(ctx, claude, id, env); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		worker := id != "plan" && id != "plain" && id != "other"
		if got := env[domain.LadoWorkerEnv] == "1"; got != worker {
			t.Fatalf("%s: %s = %q, want marked %v", id, domain.LadoWorkerEnv, env[domain.LadoWorkerEnv], worker)
		}
		wantBranches := ""
		if worker {
			wantBranches = "trunk"
		}
		if got := env[domain.LadoBaseBranchesEnv]; got != wantBranches {
			t.Fatalf("%s: %s = %q, want %q", id, domain.LadoBaseBranchesEnv, got, wantBranches)
		}
	}
}

// A workspace project's worker lists each child repository's default branch
// besides the project's own setting; auto and blanks are left out.
func TestApplyLadoSetupHomeListsWorkspaceBaseBranches(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	st := newFakeStore()
	st.projects["ws"] = domain.ProjectRecord{ID: "ws", Kind: domain.ProjectKindWorkspace, Config: domain.ProjectConfig{DefaultBranch: domain.DefaultBranchAuto}}
	st.workspaceRepo["ws"] = []domain.WorkspaceRepoRecord{
		{ProjectID: "ws", Name: "api", RelativePath: "api", DefaultBranch: "develop"},
		{ProjectID: "ws", Name: "web", RelativePath: "web", DefaultBranch: "main"},
		{ProjectID: "ws", Name: "tools", RelativePath: "tools", DefaultBranch: ""},
		{ProjectID: "ws", Name: "docs", RelativePath: "docs", DefaultBranch: "develop"},
	}
	st.sessions["s-1"] = domain.SessionRecord{ID: "s-1", ProjectID: "ws", ClientRequestID: "lado:lado-queue-1/integration/1"}
	m := New(Deps{Store: st, Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: fakeAgent{}}})
	m.SetLadoSetupHome(&fakeLadoHome{home: t.TempDir()})
	env := map[string]string{"PATH": "/bin"}
	if err := m.applyLadoSetupHome(ctx, claude, "s-1", env); err != nil {
		t.Fatal(err)
	}
	if env[domain.LadoWorkerEnv] != "1" {
		t.Fatalf("%s = %q", domain.LadoWorkerEnv, env[domain.LadoWorkerEnv])
	}
	got := domain.SplitLadoBaseBranches(env[domain.LadoBaseBranchesEnv])
	if !slices.Equal(got, []string{"develop", "main"}) {
		t.Fatalf("%s = %q, want develop and main", domain.LadoBaseBranchesEnv, env[domain.LadoBaseBranchesEnv])
	}
}

// A project the store cannot read still leaves the worker marked: the hook
// then guards main, master and the remote's default branch.
func TestApplyLadoSetupHomeMarksWorkerWithoutProject(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	st := newFakeStore()
	st.sessions["s-1"] = domain.SessionRecord{ID: "s-1", ProjectID: "mer", ClientRequestID: "lado:lado-queue-1/1"}
	m := New(Deps{Store: st, Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: fakeAgent{}}})
	m.SetLadoSetupHome(&fakeLadoHome{home: t.TempDir()})
	env := map[string]string{"PATH": "/bin"}
	if err := m.applyLadoSetupHome(ctx, claude, "s-1", env); err != nil {
		t.Fatal(err)
	}
	if env[domain.LadoWorkerEnv] != "1" {
		t.Fatalf("%s = %q", domain.LadoWorkerEnv, env[domain.LadoWorkerEnv])
	}
	if _, ok := env[domain.LadoBaseBranchesEnv]; ok {
		t.Fatalf("%s = %q, want unset", domain.LadoBaseBranchesEnv, env[domain.LadoBaseBranchesEnv])
	}
	st.getProjectErr = errors.New("disk gone")
	env = map[string]string{"PATH": "/bin"}
	m.applyLadoWorkerEnv(ctx, st.sessions["s-1"], env)
	if env[domain.LadoWorkerEnv] != "1" {
		t.Fatalf("after a failed lookup %s = %q", domain.LadoWorkerEnv, env[domain.LadoWorkerEnv])
	}
}

// routineSource returns settings for every project and counts its calls.
type routineSource struct {
	settings domain.LadoRoutineSettings
	err      error
	calls    []domain.ProjectID
}

func (s *routineSource) get(_ context.Context, id domain.ProjectID) (domain.LadoRoutineSettings, error) {
	s.calls = append(s.calls, id)
	return s.settings, s.err
}

// ladoRoutineRoles are the LADO sessions whose launch must or must not carry
// AO_LADO_ROUTINE (issue #196): every execution worker role carries it; a
// plan designer, critic, part reviewer, completion judge, gardener,
// self-watch analyst and a plain AO session never do.
func ladoRoutineRoles() map[string]struct {
	clientRequestID string
	worker          bool
} {
	const entry = domain.LadoQueueEntryID("lado-queue-1")
	type role = struct {
		clientRequestID string
		worker          bool
	}
	return map[string]role{
		"single":        {domain.LadoClientRequestID(entry, 1), true},
		"part":          {domain.LadoRunClientRequestID(domain.LadoRunRequest{Entry: entry, Role: domain.LadoRolePart, Part: "scm", Attempt: 1}), true},
		"merge":         {domain.LadoRunClientRequestID(domain.LadoRunRequest{Entry: entry, Role: domain.LadoRoleMerge, Part: "scm", Attempt: 1}), true},
		"integration":   {domain.LadoRunClientRequestID(domain.LadoRunRequest{Entry: entry, Role: domain.LadoRoleIntegration, Attempt: 1}), true},
		"designer":      {domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleDesigner, 1), false},
		"critic":        {domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleCritic, 1), false},
		"part reviewer": {domain.LadoPartReviewerClientRequestID("review-1"), false},
		"judge":         {domain.LadoJudgeClientRequestID("check-1", 1), false},
		"gardener":      {domain.LadoGardenerClientRequestID(chatTestProject, "run-1", 1), false},
		"analyst":       {domain.LadoSelfAnalystClientRequestID(chatTestProject, 7, 1), false},
		"plain":         {"", false},
		"other":         {"client-7", false},
	}
}

// wantLadoRoutine checks env's AO_LADO_ROUTINE: for a worker, the value
// ladoroutine.ForLaunch reads back as the source's settings and the session's
// artifact folder; for any other session, none.
func wantLadoRoutine(t *testing.T, m *Manager, id domain.SessionID, env map[string]string, worker bool, settings domain.LadoRoutineSettings) {
	t.Helper()
	value, ok := env[domain.LadoRoutineEnv]
	if !worker {
		if ok {
			t.Fatalf("%s: %s = %q, want unset", id, domain.LadoRoutineEnv, value)
		}
		return
	}
	launch, ok := ladoroutine.ForLaunch(env)
	if !ok {
		t.Fatalf("%s: ForLaunch refused %s = %q with %s = %q", id, domain.LadoRoutineEnv, value, domain.LadoWorkerEnv, env[domain.LadoWorkerEnv])
	}
	if want := m.artifactDir(id); want == "" || launch.ArtifactDir != want {
		t.Fatalf("%s: artifact folder %q, want %q", id, launch.ArtifactDir, want)
	}
	if !slices.Equal(launch.Settings.ExtraCommands, settings.Normalized().ExtraCommands) {
		t.Fatalf("%s: extra commands %q, want %q", id, launch.Settings.ExtraCommands, settings.ExtraCommands)
	}
}

// Every role's launch, Claude Code and Codex alike: an execution worker gets
// its project's routine settings, every other session loses the value the
// project's environment sets.
func TestApplyLadoSetupHomeSetsTheRoutineOnExecutionWorkersOnly(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	codex := fakeAgent{}
	for _, harness := range []domain.AgentHarness{domain.HarnessClaudeCode, domain.HarnessCodex} {
		t.Run(string(harness), func(t *testing.T) {
			st := newFakeStore()
			st.projects["mer"] = domain.ProjectRecord{ID: "mer", Kind: domain.ProjectKindSingleRepo}
			for name, role := range ladoRoutineRoles() {
				st.sessions[domain.SessionID(name)] = domain.SessionRecord{ID: domain.SessionID(name), ProjectID: "mer", ClientRequestID: role.clientRequestID}
			}
			m := New(Deps{Store: st, DataDir: t.TempDir(), Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: codex}})
			m.SetLadoSetupHome(&fakeLadoHome{home: t.TempDir()})
			src := &routineSource{settings: domain.LadoRoutineSettings{ExtraCommands: []string{"npm run e2e"}}}
			m.SetLadoRoutineSettings(src.get)
			agent := ports.Agent(claude)
			if harness == domain.HarnessCodex {
				agent = codex
			}
			for name, role := range ladoRoutineRoles() {
				id := domain.SessionID(name)
				env := map[string]string{"PATH": "/bin", domain.LadoWorkerEnv: "1", domain.LadoRoutineEnv: "inherited"}
				if err := m.applyLadoSetupHome(ctx, agent, id, env); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				wantLadoRoutine(t, m, id, env, role.worker, src.settings)
			}
		})
	}
}

// A project that turned the list off, settings that cannot be read and a
// daemon without a settings source all leave an execution worker without the
// value, the project's own included; the worker then asks before every
// command.
func TestApplyLadoSetupHomeLeavesTheRoutineOff(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	codex := fakeAgent{}
	for _, tc := range []struct {
		name string
		src  *routineSource
	}{
		{"turned off", &routineSource{settings: domain.LadoRoutineSettings{Disabled: true}}},
		{"unreadable", &routineSource{err: errors.New("disk gone")}},
		{"no source", nil},
	} {
		for _, agent := range []ports.Agent{claude, codex} {
			st := newFakeStore()
			st.sessions["s-1"] = domain.SessionRecord{ID: "s-1", ProjectID: "mer", ClientRequestID: "lado:lado-queue-1/1"}
			m := New(Deps{Store: st, DataDir: t.TempDir(), Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: codex}})
			m.SetLadoSetupHome(&fakeLadoHome{home: t.TempDir()})
			if tc.src != nil {
				tc.src.calls = nil
				m.SetLadoRoutineSettings(tc.src.get)
			}
			env := map[string]string{"PATH": "/bin", domain.LadoRoutineEnv: "inherited"}
			if err := m.applyLadoSetupHome(ctx, agent, "s-1", env); err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			if got, ok := env[domain.LadoRoutineEnv]; ok {
				t.Fatalf("%s: %s = %q, want unset", tc.name, domain.LadoRoutineEnv, got)
			}
			if tc.src != nil && !slices.Equal(tc.src.calls, []domain.ProjectID{"mer"}) {
				t.Fatalf("%s: settings read for %v, want mer once", tc.name, tc.src.calls)
			}
		}
	}
}

// The value goes before every return: a daemon with none of LADO's launch
// wiring, a record that cannot be read and an agent that is neither Claude
// Code nor Codex all start without an inherited AO_LADO_ROUTINE. The settings
// source alone is enough for a worker to get it.
func TestApplyLadoSetupHomeRemovesTheRoutineBeforeEveryReturn(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	codex := fakeAgent{}
	other := &recordingAgent{}
	st := newFakeStore()
	st.sessions["s-1"] = domain.SessionRecord{ID: "s-1", ProjectID: "mer", ClientRequestID: "lado:lado-queue-1/1"}
	registry := testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: codex}

	bare := New(Deps{Store: st, DataDir: t.TempDir(), Agents: registry})
	for _, agent := range []ports.Agent{claude, codex, other} {
		env := map[string]string{domain.LadoWorkerEnv: "1", domain.LadoRoutineEnv: "inherited"}
		if err := bare.applyLadoSetupHome(ctx, agent, "s-1", env); err != nil {
			t.Fatal(err)
		}
		if got, ok := env[domain.LadoRoutineEnv]; ok {
			t.Fatalf("no LADO wiring, %T: %s = %q, want unset", agent, domain.LadoRoutineEnv, got)
		}
	}

	m := New(Deps{Store: st, DataDir: t.TempDir(), Agents: registry})
	src := &routineSource{}
	m.SetLadoRoutineSettings(src.get)
	for _, agent := range []ports.Agent{claude, codex} {
		env := map[string]string{domain.LadoRoutineEnv: "inherited"}
		if err := m.applyLadoSetupHome(ctx, agent, "s-1", env); err != nil {
			t.Fatal(err)
		}
		wantLadoRoutine(t, m, "s-1", env, true, src.settings)
		env = map[string]string{domain.LadoRoutineEnv: "inherited"}
		if err := m.applyLadoSetupHome(ctx, agent, "missing", env); err != nil {
			t.Fatalf("an unreadable record without a setup home: %v", err)
		}
		if got, ok := env[domain.LadoRoutineEnv]; ok {
			t.Fatalf("unreadable record, %T: %s = %q, want unset", agent, domain.LadoRoutineEnv, got)
		}
	}
}

// The Chat paths that start an agent, for Claude Code and Codex: a spawn, a
// resume and a cold switch to the agent. An execution worker's controller
// starts with its routine settings over the project's value; a plan critic's
// and a plain session's lose the project's value.
func TestLadoRoutineReachesEveryChatStartOfAnExecutionWorker(t *testing.T) {
	ctx := context.Background()
	roles := ladoRoutineRoles()
	settings := domain.LadoRoutineSettings{ExtraCommands: []string{"npm run e2e"}}
	newManager := func(t *testing.T) (*Manager, *fakeStore, *recordingLauncher) {
		launcher := &recordingLauncher{}
		m, st, _ := newChatManager(t, launcher)
		project := st.projects[string(chatTestProject)]
		project.Config.Env = map[string]string{domain.LadoRoutineEnv: "inherited", domain.LadoWorkerEnv: "1"}
		st.projects[string(chatTestProject)] = project
		m.SetLadoSetupHome(&fakeLadoHome{home: t.TempDir()})
		m.SetLadoRoutineSettings((&routineSource{settings: settings}).get)
		return m, st, launcher
	}
	for _, harness := range []domain.AgentHarness{domain.HarnessClaudeCode, domain.HarnessCodex} {
		for _, name := range []string{"single", "integration", "critic", "plain"} {
			role := roles[name]
			t.Run(string(harness)+"/"+name+"/spawn", func(t *testing.T) {
				m, _, launcher := newManager(t)
				rec, _, _, err := m.Spawn(ctx, ports.SpawnConfig{
					ProjectID: chatTestProject, Kind: domain.KindWorker, Harness: harness,
					RequestedMode: domain.SessionModeChat, ClientRequestID: role.clientRequestID,
				})
				if err != nil {
					t.Fatalf("Spawn: %v", err)
				}
				if len(launcher.started) != 1 {
					t.Fatalf("Chat starts = %d, want 1", len(launcher.started))
				}
				wantLadoRoutine(t, m, rec.ID, launcher.started[0].Env, role.worker, settings)
			})
			t.Run(string(harness)+"/"+name+"/resume", func(t *testing.T) {
				m, st, launcher := newManager(t)
				seedChatResumeSession(st, domain.ActivityExited)
				rec := st.sessions["mer-1"]
				rec.Harness = harness
				rec.ClientRequestID = role.clientRequestID
				st.sessions["mer-1"] = rec
				if _, err := m.ResumeAgentWithMode(ctx, "mer-1"); err != nil {
					t.Fatalf("ResumeAgentWithMode: %v", err)
				}
				if len(launcher.started) != 1 {
					t.Fatalf("Chat starts = %d, want 1", len(launcher.started))
				}
				wantLadoRoutine(t, m, "mer-1", launcher.started[0].Env, role.worker, settings)
			})
			t.Run(string(harness)+"/"+name+"/cold switch", func(t *testing.T) {
				m, st, _ := newManager(t)
				seedExitedChatSession(st, "mer-1")
				rec := st.sessions["mer-1"]
				rec.ClientRequestID = role.clientRequestID
				st.sessions["mer-1"] = rec
				var got ChatStart
				if err := m.LaunchColdChatSwitch(ctx, "mer-1", harness, func(_ context.Context, cfg ChatStart) error {
					got = cfg
					return nil
				}); err != nil {
					t.Fatalf("cold switch to %s: %v", harness, err)
				}
				env := got.Env
				if got.PrepareControllerEnv != nil {
					var err error
					if env, err = got.PrepareControllerEnv(ctx, got.ExpectedControllerOwner); err != nil {
						t.Fatalf("PrepareControllerEnv: %v", err)
					}
				}
				wantLadoRoutine(t, m, "mer-1", env, role.worker, settings)
			})
		}
	}
}
