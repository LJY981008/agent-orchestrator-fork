package sessionmanager

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	claudeagent "github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/claudecode"
	"github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/hooksjson"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// fakeLadoHome stands in for LADO's config homes: it points a launch at home
// and records what it was asked, after checking with before.
type fakeLadoHome struct {
	home   string
	err    error
	before func(ports.LadoSetupHomeInput)
	calls  []ports.LadoSetupHomeInput
}

func (h *fakeLadoHome) OwnsHome(configDir string) bool {
	return h.home != "" && filepath.Clean(configDir) == filepath.Clean(h.home)
}

func (h *fakeLadoHome) PrepareClaudeHome(_ context.Context, in ports.LadoSetupHomeInput) (map[string]string, error) {
	if h.before != nil {
		h.before(in)
	}
	// The caller sets the result over this very map.
	in.Env = maps.Clone(in.Env)
	h.calls = append(h.calls, in)
	if h.err != nil {
		return nil, h.err
	}
	return map[string]string{"CLAUDE_CONFIG_DIR": h.home, "CLAUDE_SECURESTORAGE_CONFIG_DIR": "/login"}, nil
}

// trusted reports whether the .claude.json in dir trusts the workspace.
func trusted(t *testing.T, dir, workspace string) bool {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, ".claude.json"))
	if errors.Is(err, os.ErrNotExist) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Projects map[string]struct {
			HasTrustDialogAccepted bool `json:"hasTrustDialogAccepted"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	return config.Projects[filepath.ToSlash(workspace)].HasTrustDialogAccepted
}

func TestPrepareWorkspaceBuildsTheLadoHomeFirst(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	st := newFakeStore()
	st.sessions["s-1"] = domain.SessionRecord{ID: "s-1", ProjectID: "mer", ClientRequestID: "lado:lado-queue-1/1"}
	m := New(Deps{Store: st, Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: fakeAgent{}}})
	workspace := t.TempDir()
	account := t.TempDir()
	home := t.TempDir()
	lado := &fakeLadoHome{home: home, before: func(ports.LadoSetupHomeInput) {
		if trusted(t, home, workspace) {
			t.Fatal("AO wrote the workspace's trust before LADO built the home")
		}
	}}

	// A nil hook keeps upstream behavior: the trust goes where the launch
	// environment points.
	env := map[string]string{"CLAUDE_CONFIG_DIR": account}
	if err := m.prepareWorkspace(ctx, claude, "s-1", workspace, "", "", ports.AgentConfig{}, env, workspaceRestoreContext{}, false); err != nil {
		t.Fatalf("prepareWorkspace without a hook: %v", err)
	}
	if env["CLAUDE_CONFIG_DIR"] != account || len(env) != 1 || !trusted(t, account, workspace) {
		t.Fatalf("env %v without a hook, want it as it was and the trust in the account folder", env)
	}

	m.SetLadoSetupHome(lado)
	env = map[string]string{"CLAUDE_CONFIG_DIR": account}
	if err := m.prepareWorkspace(ctx, claude, "s-1", workspace, "", "", ports.AgentConfig{}, env, workspaceRestoreContext{}, false); err != nil {
		t.Fatalf("prepareWorkspace: %v", err)
	}
	if len(lado.calls) != 1 || lado.calls[0].SessionID != "s-1" || lado.calls[0].ProjectID != "mer" || lado.calls[0].ClientRequestID != "lado:lado-queue-1/1" || lado.calls[0].Env["CLAUDE_CONFIG_DIR"] != account {
		t.Fatalf("hook calls %+v, want the session's project, client request and launch environment", lado.calls)
	}
	if env["CLAUDE_CONFIG_DIR"] != home || env["CLAUDE_SECURESTORAGE_CONFIG_DIR"] != "/login" {
		t.Fatalf("env %v, want the LADO home", env)
	}
	if !trusted(t, home, workspace) {
		t.Fatal("the workspace's trust is not in the home's .claude.json")
	}

	// Other agents never reach the hook.
	if err := m.prepareWorkspace(ctx, fakeAgent{}, "s-1", workspace, "", "", ports.AgentConfig{}, map[string]string{}, workspaceRestoreContext{}, false); err != nil || len(lado.calls) != 1 {
		t.Fatalf("prepareWorkspace for Codex = %v with %d hook calls, want no call", err, len(lado.calls))
	}

	// A hook error fails the launch before anything is installed.
	other := t.TempDir()
	lado.before, lado.err = nil, errors.New("LADO_SETUP_HOME_FAILED")
	if err := m.prepareWorkspace(ctx, claude, "s-1", other, "", "", ports.AgentConfig{}, map[string]string{"CLAUDE_CONFIG_DIR": account}, workspaceRestoreContext{}, false); !errors.Is(err, lado.err) {
		t.Fatalf("prepareWorkspace with a failing hook = %v, want its error", err)
	}
	if entries, err := os.ReadDir(other); err != nil || len(entries) != 0 {
		t.Fatalf("a failed launch installed %v (%v)", entries, err)
	}
}

func TestChatResumeBuildsTheLadoHome(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	ctx := context.Background()
	store := sqlitetest.MustOpenAt(t, t.TempDir())
	if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: "proj", Path: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	created, err := store.CreateSession(ctx, domain.SessionRecord{
		ProjectID: "proj", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, Mode: domain.SessionModeChat,
		ClientRequestID: "lado:lado-queue-1/1",
		Metadata: domain.SessionMetadata{
			WorkspacePath: t.TempDir(), Branch: "ao/session",
			ProviderConversationID: "92fadfcb-3d31-4dd6-93c1-097bf823cc19", ControllerGeneration: "chat-generation",
		},
		Activity:      domain.Activity{State: domain.ActivityExited, LastActivityAt: now},
		FirstSignalAt: now, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateConversation(ctx, "conversation-1", domain.ConversationScopeSession, "proj", created.ID, now); err != nil {
		t.Fatal(err)
	}
	launcher := &recordingLauncher{}
	manager := New(Deps{
		Runtime: &fakeRuntime{}, Agents: singleAgent{agent: claudeagent.New()}, Workspace: &fakeWorkspace{},
		Store: store, Messenger: &fakeMessenger{}, Chat: launcher,
		Lifecycle: &sqliteTransitionLifecycle{store: store},
		LookPath:  func(string) (string, error) { return "/bin/true", nil },
	})
	lado := &fakeLadoHome{home: "/state/lado/homes/s/claude", err: errors.New("LADO_SETUP_HOME_FAILED")}
	manager.SetLadoSetupHome(lado)

	// A hook error fails the resume before a controller starts.
	if _, err := manager.ResumeAgentWithMode(ctx, created.ID); !errors.Is(err, lado.err) || len(launcher.started) != 0 {
		t.Fatalf("resume with a failing hook = %v with %d controllers, want its error and none", err, len(launcher.started))
	}

	lado.err = nil
	if _, err := manager.ResumeAgentWithMode(ctx, created.ID); err != nil {
		t.Fatalf("ResumeAgentWithMode: %v", err)
	}
	if len(launcher.started) != 1 {
		t.Fatalf("started %d chat controllers, want 1", len(launcher.started))
	}
	// The controller's own environment, which the driver launches with.
	if env := launcher.started[0].Env; env["CLAUDE_CONFIG_DIR"] != lado.home || env["CLAUDE_SECURESTORAGE_CONFIG_DIR"] != "/login" {
		t.Fatalf("controller env %v, want the LADO home", env)
	}
	last := lado.calls[len(lado.calls)-1]
	if last.SessionID != created.ID || last.ProjectID != "proj" || last.ClientRequestID != "lado:lado-queue-1/1" {
		t.Fatalf("hook call %+v, want the session's project and client request", last)
	}
}

// A LADO plan worker's Claude Code launch is marked, so AO's hook command
// decides its tool calls and the Chat driver passes its tool lists; another
// session's is not.
func TestApplyLadoSetupHomeMarksPlanWorkers(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	st := newFakeStore()
	st.sessions["plan-1"] = domain.SessionRecord{ID: "plan-1", ProjectID: "mer", ClientRequestID: domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleCritic, 1)}
	st.sessions["s-1"] = domain.SessionRecord{ID: "s-1", ProjectID: "mer", ClientRequestID: "lado:lado-queue-1/1"}
	m := New(Deps{Store: st, Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: fakeAgent{}}})
	m.SetLadoSetupHome(&fakeLadoHome{home: t.TempDir()})
	for id, want := range map[domain.SessionID]string{"plan-1": "1", "s-1": ""} {
		env := map[string]string{"PATH": "/bin"}
		if err := m.applyLadoSetupHome(ctx, claude, id, env); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if env[domain.LadoPlanWorkerEnv] != want {
			t.Fatalf("%s: %s = %q, want %q", id, domain.LadoPlanWorkerEnv, env[domain.LadoPlanWorkerEnv], want)
		}
	}
}

// A knowledge gardener's launch is marked as a read-only session and as a
// gardener, on Claude Code and in the Chat base environment Codex and the
// Chat driver read; a plan worker drops a gardener mark it inherited, and
// another session gets neither (#113).
func TestLadoReadOnlySessionsAreMarked(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	st := newFakeStore()
	st.sessions["garden-1"] = domain.SessionRecord{ID: "garden-1", ProjectID: "mer", ClientRequestID: domain.LadoGardenerClientRequestID("mer", "run-1", 2)}
	st.sessions["plan-1"] = domain.SessionRecord{ID: "plan-1", ProjectID: "mer", ClientRequestID: domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleDesigner, 1)}
	st.sessions["s-1"] = domain.SessionRecord{ID: "s-1", ProjectID: "mer", ClientRequestID: "lado:lado-queue-1/1"}
	st.sessions["fake-1"] = domain.SessionRecord{ID: "fake-1", ProjectID: "mer", ClientRequestID: "lado:garden/mer/run-1"}
	m := New(Deps{Store: st, Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: fakeAgent{}}})
	m.SetLadoSetupHome(&fakeLadoHome{home: t.TempDir()})
	want := map[domain.SessionID][2]string{"garden-1": {"1", "1"}, "plan-1": {"1", ""}, "s-1": {"", ""}, "fake-1": {"", ""}}
	for id, marks := range want {
		inherited := map[string]string{"PATH": "/bin"}
		if id == "plan-1" {
			inherited[domain.LadoKnowledgeGardenerEnv] = "1"
		}
		claudeEnv := maps.Clone(inherited)
		if err := m.applyLadoSetupHome(ctx, claude, id, claudeEnv); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		chatEnv := maps.Clone(inherited)
		if _, err := m.chatMCPServers(ctx, st.sessions[id], domain.HarnessCodex, "", chatEnv); err != nil {
			t.Fatalf("%s: chat servers: %v", id, err)
		}
		for name, env := range map[string]map[string]string{"claude": claudeEnv, "chat": chatEnv} {
			if env[domain.LadoPlanWorkerEnv] != marks[0] || env[domain.LadoKnowledgeGardenerEnv] != marks[1] {
				t.Errorf("%s %s: plan worker %q gardener %q, want %q %q", id, name,
					env[domain.LadoPlanWorkerEnv], env[domain.LadoKnowledgeGardenerEnv], marks[0], marks[1])
			}
		}
	}
}

// A part reviewer's launch is marked as a read-only session and as a part
// reviewer, on Claude Code and in the Chat base environment Codex and the
// Chat driver read, and drops a gardener mark it inherited; every other
// session, read-only or not, drops a part reviewer mark it inherited (#106).
func TestLadoPartReviewersAreMarked(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	st := newFakeStore()
	st.sessions["review-1"] = domain.SessionRecord{ID: "review-1", ProjectID: "mer", ClientRequestID: domain.LadoPartReviewerClientRequestID("lado-part-review-1")}
	st.sessions["garden-1"] = domain.SessionRecord{ID: "garden-1", ProjectID: "mer", ClientRequestID: domain.LadoGardenerClientRequestID("mer", "run-1", 2)}
	st.sessions["plan-1"] = domain.SessionRecord{ID: "plan-1", ProjectID: "mer", ClientRequestID: domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleCritic, 1)}
	st.sessions["s-1"] = domain.SessionRecord{ID: "s-1", ProjectID: "mer", ClientRequestID: "lado:lado-queue-1/1"}
	st.sessions["fake-1"] = domain.SessionRecord{ID: "fake-1", ProjectID: "mer", ClientRequestID: "lado:part-review/a/b"}
	m := New(Deps{Store: st, Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: fakeAgent{}}})
	m.SetLadoSetupHome(&fakeLadoHome{home: t.TempDir()})
	// plan worker, gardener, part reviewer
	want := map[domain.SessionID][3]string{
		"review-1": {"1", "", "1"},
		"garden-1": {"1", "1", ""},
		"plan-1":   {"1", "", ""},
		"s-1":      {"", "", ""},
		"fake-1":   {"", "", ""},
	}
	for id, marks := range want {
		inherited := map[string]string{"PATH": "/bin", domain.LadoPartReviewerEnv: "1"}
		if id == "review-1" {
			inherited = map[string]string{"PATH": "/bin", domain.LadoKnowledgeGardenerEnv: "1"}
		}
		claudeEnv := maps.Clone(inherited)
		if err := m.applyLadoSetupHome(ctx, claude, id, claudeEnv); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		chatEnv := maps.Clone(inherited)
		if _, err := m.chatMCPServers(ctx, st.sessions[id], domain.HarnessCodex, "", chatEnv); err != nil {
			t.Fatalf("%s: chat servers: %v", id, err)
		}
		for name, env := range map[string]map[string]string{"claude": claudeEnv, "chat": chatEnv} {
			got := [3]string{env[domain.LadoPlanWorkerEnv], env[domain.LadoKnowledgeGardenerEnv], env[domain.LadoPartReviewerEnv]}
			if got != marks {
				t.Errorf("%s %s: plan worker, gardener, part reviewer marks = %q, want %q", id, name, got, marks)
			}
		}
	}
}

// A self-watch analyst's launch is marked as a read-only session and as an
// analyst, and loses an inherited gardener mark, on Claude Code, on Codex and
// in the Chat base environment. A plan worker, a gardener, a judge and every
// other session lose an inherited analyst mark, so the hook never gives them
// the analyst's report command (#170).
func TestLadoSelfAnalystIsMarked(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	codex := fakeAgent{}
	st := newFakeStore()
	st.sessions["self-1"] = domain.SessionRecord{ID: "self-1", ProjectID: "mer", ClientRequestID: domain.LadoSelfAnalystClientRequestID("mer", 7, 1)}
	st.sessions["garden-1"] = domain.SessionRecord{ID: "garden-1", ProjectID: "mer", ClientRequestID: domain.LadoGardenerClientRequestID("mer", "run-1", 1)}
	st.sessions["plan-1"] = domain.SessionRecord{ID: "plan-1", ProjectID: "mer", ClientRequestID: domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleDesigner, 1)}
	st.sessions["judge-1"] = domain.SessionRecord{ID: "judge-1", ProjectID: "mer", ClientRequestID: domain.LadoJudgeClientRequestID("lado-completion-abc", 1)}
	st.sessions["s-1"] = domain.SessionRecord{ID: "s-1", ProjectID: "mer", ClientRequestID: "lado:lado-queue-1/1"}
	st.sessions["other-1"] = domain.SessionRecord{ID: "other-1", ProjectID: "mer"}
	st.sessions["fake-1"] = domain.SessionRecord{ID: "fake-1", ProjectID: "mer", ClientRequestID: "lado:selfwatch/mer/7"}
	m := New(Deps{Store: st, Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: codex}})
	m.SetLadoSetupHome(&fakeLadoHome{home: t.TempDir()})

	// want: plan worker, analyst and gardener marks.
	want := map[domain.SessionID][3]string{
		"self-1":   {"1", "1", ""},
		"garden-1": {"1", "", "1"},
		"plan-1":   {"1", "", ""},
		"judge-1":  {"1", "", ""},
		"s-1":      {"", "", ""},
		"other-1":  {"", "", ""},
		"fake-1":   {"", "", ""},
	}
	for id, marks := range want {
		inherited := map[string]string{"PATH": "/bin", domain.LadoSelfAnalystEnv: "1"}
		if id == "self-1" {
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
			got := [3]string{env[domain.LadoPlanWorkerEnv], env[domain.LadoSelfAnalystEnv], env[domain.LadoKnowledgeGardenerEnv]}
			if got != marks {
				t.Errorf("%s %s: plan worker, analyst, gardener marks = %q, want %q", id, name, got, marks)
			}
		}
	}
}

const ladoClaudeHookPrefix = "ao hooks claude-code "

// ladoInstalledHooks reads the AO commands in workspace's Claude Code
// settings: event, then command, then its matcher ("" for none).
func ladoInstalledHooks(t *testing.T, workspace string) map[string]map[string]string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(workspace, ".claude", "settings.local.json"))
	if err != nil {
		t.Fatal(err)
	}
	var settings struct {
		Hooks map[string][]hooksjson.MatcherGroup `json:"hooks"`
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]string{}
	for event, groups := range settings.Hooks {
		for _, group := range groups {
			for _, hook := range group.Hooks {
				if !strings.HasPrefix(hook.Command, ladoClaudeHookPrefix) {
					continue
				}
				if out[event] == nil {
					out[event] = map[string]string{}
				}
				matcher := ""
				if group.Matcher != nil {
					matcher = *group.Matcher
				}
				out[event][hook.Command] = matcher
			}
		}
	}
	return out
}

func assertLadoGuardHooks(t *testing.T, stage string, hooks map[string]map[string]string) {
	t.Helper()
	if matcher, ok := hooks["PreToolUse"][ladoClaudeHookPrefix+"pre-tool-use"]; !ok || matcher != "" {
		t.Fatalf("%s: PreToolUse = %v, want the hook command for every tool", stage, hooks["PreToolUse"])
	}
	if _, ok := hooks["PermissionRequest"][ladoClaudeHookPrefix+"permission-request"]; !ok {
		t.Fatalf("%s: PermissionRequest = %v, want the hook command", stage, hooks["PermissionRequest"])
	}
}

// Issue #251: upstream's Chat hook set (#12045) leaves out the hooks LADO's
// guards run in. Every kind of LADO session gets the guard hooks back in
// Chat mode, a session with a recheck block gets SessionStart back, and any
// other Chat session gets upstream's set unchanged.
func TestChatLaunchInstallsLadoGuardHooksForEveryLadoSession(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	st := newFakeStore()
	dataDir := t.TempDir()
	m := New(Deps{Store: st, DataDir: dataDir, Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: fakeAgent{}}})
	m.SetLadoSetupHome(&fakeLadoHome{home: t.TempDir()})
	m.SetLadoLaunchValues(compactValues(t, map[domain.ProjectID]bool{"mer": true}, nil))
	m.SetWorkGate(&launchingWorkGate{
		readOnly: map[domain.SessionID]bool{"auto-r": true},
		worker:   map[domain.SessionID]bool{"auto-w": true},
	})

	upstream := t.TempDir()
	if err := claude.GetAgentHooks(ctx, ports.WorkspaceHookConfig{SessionID: "ref", WorkspacePath: upstream, DataDir: t.TempDir(), ChatMode: true}); err != nil {
		t.Fatal(err)
	}
	upstreamHooks := ladoInstalledHooks(t, upstream)

	for _, tt := range []struct {
		name             string
		rec              domain.SessionRecord
		guarded, recheck bool
	}{
		{name: "execution worker", rec: domain.SessionRecord{ClientRequestID: domain.LadoClientRequestID("entry-1", 1)}, guarded: true, recheck: true},
		{name: "part worker", rec: domain.SessionRecord{ClientRequestID: "lado:entry-1/api/1"}, guarded: true},
		{name: "plan designer", rec: domain.SessionRecord{ClientRequestID: domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleDesigner, 1)}, guarded: true},
		{name: "plan critic", rec: domain.SessionRecord{ClientRequestID: domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleCritic, 1)}, guarded: true},
		{name: "knowledge gardener", rec: domain.SessionRecord{ClientRequestID: domain.LadoGardenerClientRequestID("mer", "run-1", 1)}, guarded: true},
		{name: "completion judge", rec: domain.SessionRecord{ClientRequestID: domain.LadoJudgeClientRequestID("lado-completion-abc", 1)}, guarded: true},
		{name: "part reviewer", rec: domain.SessionRecord{ClientRequestID: domain.LadoPartReviewerClientRequestID("lado-part-review-1")}, guarded: true},
		{name: "self-watch analyst", rec: domain.SessionRecord{ClientRequestID: domain.LadoSelfAnalystClientRequestID("mer", 7, 1)}, guarded: true},
		{name: "read-only automation", rec: domain.SessionRecord{ID: "auto-r"}, guarded: true},
		{name: "worker automation", rec: domain.SessionRecord{ID: "auto-w"}, guarded: true},
		{name: "LADO orchestrator", rec: domain.SessionRecord{Kind: domain.KindOrchestrator}, guarded: true},
		{name: "worker with a recheck block outside LADO mode", rec: domain.SessionRecord{ProjectID: "other"}, recheck: true},
		{name: "orchestrator with a recheck block outside LADO mode", rec: domain.SessionRecord{ProjectID: "other", Kind: domain.KindOrchestrator}, recheck: true},
		{name: "other Chat session", rec: domain.SessionRecord{ProjectID: "other"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rec := tt.rec
			if rec.ID == "" {
				rec.ID = domain.SessionID(strings.ReplaceAll(tt.name, " ", "-"))
			}
			if rec.ProjectID == "" {
				rec.ProjectID = "mer"
			}
			if rec.Kind == "" {
				rec.Kind = domain.KindWorker
			}
			st.sessions[rec.ID] = rec
			if tt.recheck {
				path := domain.LadoRecheckPath(dataDir, rec.ID)
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("recheck"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			workspace := t.TempDir()
			env := map[string]string{"PATH": "/bin"}
			if err := m.prepareWorkspace(ctx, claude, rec.ID, workspace, "", "", ports.AgentConfig{}, env, workspaceRestoreContext{}, true); err != nil {
				t.Fatalf("prepareWorkspace: %v", err)
			}
			hooks := ladoInstalledHooks(t, workspace)
			if !tt.guarded && !tt.recheck {
				if !reflect.DeepEqual(hooks, upstreamHooks) {
					t.Fatalf("hooks = %v, want upstream's Chat set %v", hooks, upstreamHooks)
				}
				return
			}
			if tt.guarded {
				assertLadoGuardHooks(t, tt.name, hooks)
			} else if hooks["PreToolUse"][ladoClaudeHookPrefix+"pre-tool-use"] != "^Artifact$" || len(hooks["PermissionRequest"]) != 0 {
				t.Fatalf("PreToolUse %v, PermissionRequest %v; want upstream's Chat hooks", hooks["PreToolUse"], hooks["PermissionRequest"])
			}
			if _, ok := hooks["SessionStart"][ladoClaudeHookPrefix+"session-start"]; ok != tt.recheck {
				t.Fatalf("SessionStart = %v, want it only with a recheck block", hooks["SessionStart"])
			}
		})
	}
}

// Issue #251: the guard hooks are in place after a first Chat start
// (launchChatController), after a subagent that borrows the worker's folder
// installs its own hooks there (prepareSubagentWorkspace) and after a Chat
// resume (resumeChatController).
func TestLadoGuardHooksSurviveChatStartsAndBorrowingSubagents(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	ctx := context.Background()
	claude := claudeagent.New()
	workspace := t.TempDir()
	launcher := &recordingLauncher{}
	st := newFakeStore()
	st.projects["mer"] = domain.ProjectRecord{ID: "mer", Config: testRoleAgents()}
	m := New(Deps{
		Runtime: &fakeRuntime{}, Agents: testAgentRegistry{domain.HarnessClaudeCode: claude}, Workspace: &fakeWorkspace{path: workspace},
		Store: st, Messenger: &fakeMessenger{}, Chat: launcher, Lifecycle: &fakeLCM{store: st}, DataDir: t.TempDir(),
		LookPath: func(string) (string, error) { return "/bin/true", nil },
	})
	m.SetLadoLaunchValues(compactValues(t, map[domain.ProjectID]bool{"mer": true}, nil))
	if _, _, _, err := m.Spawn(ctx, ports.SpawnConfig{
		ProjectID: "mer", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, Prompt: "go",
		RequestedMode: domain.SessionModeChat, ClientRequestID: domain.LadoClientRequestID("entry-1", 1), ClientRequestHash: "hash",
	}); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if len(launcher.started) != 1 || launcher.started[0].Env[domain.LadoWorkerEnv] != "1" {
		t.Fatalf("started %d controllers, want one with %s", len(launcher.started), domain.LadoWorkerEnv)
	}
	assertLadoGuardHooks(t, "first start", ladoInstalledHooks(t, workspace))

	sub := domain.SessionRecord{ID: "sub-1", ProjectID: "mer", Kind: domain.KindSubagent, Harness: domain.HarnessClaudeCode}
	st.sessions[sub.ID] = sub
	launch := subagentLaunch{record: sub, cfg: ports.SpawnConfig{Harness: domain.HarnessClaudeCode}}
	if err := m.prepareSubagentWorkspace(ctx, claude, launch, workspace, "", map[string]string{"PATH": "/bin"}); err != nil {
		t.Fatalf("prepareSubagentWorkspace: %v", err)
	}
	assertLadoGuardHooks(t, "borrowing subagent", ladoInstalledHooks(t, workspace))

	start := ladoResumeOwing(t, true, "lado:entry-1/integration/1", true)
	if start.Env[domain.LadoWorkerEnv] != "1" {
		t.Fatalf("resumed controller env %s = %q, want 1", domain.LadoWorkerEnv, start.Env[domain.LadoWorkerEnv])
	}
	assertLadoGuardHooks(t, "resume", ladoInstalledHooks(t, start.WorkspacePath))
}
