package sessionmanager

// LADO fork: the worker gate and LADO's launch values on upstream's provider
// switches (provider_switch_tui.go, chat_cold_switch.go, lado_switch.go),
// which replaced the agent switch LADO hooked before (agent_switching.go).

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

func fastTUISwitch(t *testing.T) {
	t.Helper()
	settle, poll := tuiSwitchTargetSettle, tuiSwitchTargetSettlePoll
	tuiSwitchTargetSettle, tuiSwitchTargetSettlePoll = 20*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { tuiSwitchTargetSettle, tuiSwitchTargetSettlePoll = settle, poll })
}

// newLadoTUISwitchManager is an idle Claude Code terminal session on sonnet,
// low effort, with LADO's gate installed.
func newLadoTUISwitchManager(t *testing.T, gate *recordingWorkGate) (*Manager, *fakeStore, *recordingAgent) {
	t.Helper()
	fastTUISwitch(t)
	st := newFakeStore()
	st.projects["mer"] = domain.ProjectRecord{ID: "mer", Config: testRoleAgents()}
	rec := mkLive("mer-1")
	rec.Harness, rec.Mode, rec.Kind = domain.HarnessClaudeCode, domain.SessionModeTUI, domain.KindWorker
	rec.Activity.State = domain.ActivityIdle
	rec.Metadata.Branch, rec.Metadata.Model, rec.Metadata.Effort, rec.Metadata.AgentSessionID = "branch", "sonnet", "low", "own-native"
	rec.Metadata.Permissions = domain.PermissionModeDefault
	st.sessions[rec.ID] = rec
	agent := &recordingAgent{}
	m := New(Deps{Runtime: &childProbeRuntime{fakeRuntime: &fakeRuntime{}, childAlive: true}, Agents: singleAgent{agent: agent},
		Workspace: &fakeWorkspace{}, Store: &launchOptionsFakeStore{fakeStore: st}, Messenger: &fakeMessenger{}, Lifecycle: &fakeLCM{store: st},
		LookPath: func(string) (string, error) { return "/bin/true", nil }})
	m.SetWorkGate(gate)
	return m, st, agent
}

// A LADO execution keeps its approved agent and model on a terminal provider
// switch; nothing stops or starts when the gate refuses.
func TestTUIProviderSwitchOfALadoExecutionIsRefused(t *testing.T) {
	refusal := errors.New("refused by LADO")
	for name, request := range map[string]domain.ProviderSwitchRequest{
		"another agent": {TargetHarness: domain.HarnessMuse},
		"another model": {TargetHarness: domain.HarnessClaudeCode, Model: "opus"},
	} {
		t.Run(name, func(t *testing.T) {
			gate := &recordingWorkGate{executionErr: refusal}
			m, st, agent := newLadoTUISwitchManager(t, gate)
			before := st.sessions["mer-1"]
			if err := m.SwitchTUIProvider(context.Background(), "mer-1", request); !errors.Is(err, refusal) {
				t.Fatalf("SwitchTUIProvider = %v, want the gate's refusal", err)
			}
			if want := []domain.SessionID{"mer-1"}; !reflect.DeepEqual(gate.changes, want) {
				t.Fatalf("gate saw %v, want %v", gate.changes, want)
			}
			after := st.sessions["mer-1"]
			if after.Harness != before.Harness || after.Metadata.Model != before.Metadata.Model ||
				after.Metadata.RuntimeHandleID != before.Metadata.RuntimeHandleID || agent.restoreCalls+agent.launchCalls != 0 {
				t.Fatalf("after a refusal: harness %q model %q handle %q, %d starts; want the session untouched",
					after.Harness, after.Metadata.Model, after.Metadata.RuntimeHandleID, agent.restoreCalls+agent.launchCalls)
			}
		})
	}
}

// The same agent and model on another effort is not an execution change, and
// a new approval mode only has to stay under the execution's ceiling.
func TestTUIProviderSwitchOfALadoExecutionKeepsItsAgentAndModel(t *testing.T) {
	ctx := context.Background()
	gate := &recordingWorkGate{executionErr: errors.New("refused by LADO")}
	m, st, agent := newLadoTUISwitchManager(t, gate)
	if err := m.SwitchTUIProvider(ctx, "mer-1", domain.ProviderSwitchRequest{TargetHarness: domain.HarnessClaudeCode, Model: "Sonnet", Effort: "high"}); err != nil {
		t.Fatalf("effort change: %v", err)
	}
	if len(gate.changes) != 0 || len(gate.configModes) != 0 || agent.restoreCalls != 1 || agent.lastRestore.Config.Effort != "high" {
		t.Fatalf("effort change asked %v/%v and resumed %d times, want no question and one resume", gate.changes, gate.configModes, agent.restoreCalls)
	}

	ceiling := errors.New("above the ceiling")
	gate.configErr = ceiling
	err := m.SwitchTUIProvider(ctx, "mer-1", domain.ProviderSwitchRequest{TargetHarness: domain.HarnessClaudeCode, PermissionMode: domain.PermissionModeBypassPermissions})
	if !errors.Is(err, ceiling) || !reflect.DeepEqual(gate.configModes, []domain.PermissionMode{domain.PermissionModeBypassPermissions}) || len(gate.changes) != 0 {
		t.Fatalf("approval change = %v after asking %v/%v, want the ceiling refusal", err, gate.changes, gate.configModes)
	}
	if got := st.sessions["mer-1"].Metadata.Permissions; got != domain.PermissionModeDefault || agent.restoreCalls != 1 {
		t.Fatalf("after the refusal: permissions %q, %d resumes; want them untouched", got, agent.restoreCalls)
	}
}

// A terminal switch to another agent builds LADO's section for that agent.
func TestTUIProviderSwitchBuildsTheTargetsLadoSection(t *testing.T) {
	m, _, _ := newLadoTUISwitchManager(t, &recordingWorkGate{})
	source := &recordingLadoSource{}
	m.SetLadoPrompt(source.section)
	if err := m.SwitchTUIProvider(context.Background(), "mer-1", domain.ProviderSwitchRequest{TargetHarness: domain.HarnessMuse, HandoffNote: "NOTE"}); err != nil {
		t.Fatalf("SwitchTUIProvider: %v", err)
	}
	if asked := source.asked(); len(asked) == 0 || asked[0].harness != domain.HarnessMuse {
		t.Fatalf("the target's LADO section was asked for %+v, want %s", asked, domain.HarnessMuse)
	}
}

func TestColdChatSwitchOfALadoExecutionIsRefused(t *testing.T) {
	m, st, _ := newChatManager(t, &recordingLauncher{})
	seedExitedChatSession(st, "mer-1")
	refusal := errors.New("refused by LADO")
	gate := &recordingWorkGate{executionErr: refusal}
	m.SetWorkGate(gate)
	started := false
	err := m.LaunchColdChatSwitch(context.Background(), "mer-1", domain.HarnessClaudeCode, func(context.Context, ChatStart) error {
		started = true
		return nil
	})
	if !errors.Is(err, refusal) || started || !reflect.DeepEqual(gate.changes, []domain.SessionID{"mer-1"}) {
		t.Fatalf("cold switch = %v, started %v, gate saw %v; want the refusal before anything starts", err, started, gate.changes)
	}
}

// Upstream's usage-limit handoff moves a session to another account of the
// same agent on the same model. That is no execution change: the gate is not
// asked and the move completes.
func TestAccountTransitionOfALadoExecutionIsNotRefused(t *testing.T) {
	manager, store, _, _, accounts, _ := newAccountTransitionManager(t, domain.SessionModeTUI)
	gate := &recordingWorkGate{executionErr: errors.New("refused by LADO")}
	manager.SetWorkGate(gate)
	transition, err := manager.StartAccountTransition(context.Background(), "session-1", "acct-b", domain.SessionInterfaceTransitionDrain)
	if err != nil {
		t.Fatalf("StartAccountTransition: %v", err)
	}
	if settled := awaitTransition(t, store, transition.ID); settled.Phase != domain.SessionInterfaceTransitionCompleted {
		t.Fatalf("phase = %s, error = %s %s", settled.Phase, settled.ErrorCode, settled.ErrorDetail)
	}
	if got := accounts.boundTo("session-1"); got != "acct-b" || len(gate.changes) != 0 {
		t.Fatalf("binding %q after asking the gate %v, want acct-b without asking", got, gate.changes)
	}
}

// A cold Chat switch to Codex launches with LADO's section for Codex, the
// servers LADO manages for Codex and the run's plan folder; a cold switch to
// Claude Code runs its controller on the LADO config home.
func TestColdChatSwitchCarriesLadoLaunchValues(t *testing.T) {
	ctx := context.Background()
	m, st, _ := newChatManager(t, &recordingLauncher{})
	m.executable = func() (string, error) { return "/opt/ao/bin/ao", nil }
	seedExitedChatSession(st, "mer-1")
	source := &recordingLadoSource{}
	m.SetLadoPrompt(source.section)
	servers := &fakeLadoChatServers{}
	m.SetLadoChatServers(servers.servers)
	var got ChatStart
	keep := func(_ context.Context, cfg ChatStart) error {
		got = cfg
		return nil
	}
	if err := m.LaunchColdChatSwitch(ctx, "mer-1", domain.HarnessCodex, keep); err != nil {
		t.Fatalf("cold switch to Codex: %v", err)
	}
	if asked := source.asked(); len(asked) == 0 || asked[0].harness != domain.HarnessCodex {
		t.Fatalf("the target's LADO section was asked for %+v, want Codex", asked)
	}
	if names := serverNames(got.MCPServers); !slices.Contains(names, "docs") || slices.Contains(names, "AO") {
		t.Fatalf("Codex target servers %v, want LADO's adopted one and never one named like AO's", names)
	}

	home := &fakeLadoHome{home: t.TempDir()}
	m.SetLadoSetupHome(home)
	if err := m.LaunchColdChatSwitch(ctx, "mer-1", domain.HarnessClaudeCode, keep); err != nil {
		t.Fatalf("cold switch to Claude Code: %v", err)
	}
	if names := serverNames(got.MCPServers); slices.Contains(names, "docs") {
		t.Fatalf("Claude Code target servers %v, want none of LADO's Codex servers", names)
	}
	env, err := got.PrepareControllerEnv(ctx, got.ExpectedControllerOwner)
	if err != nil {
		t.Fatalf("PrepareControllerEnv: %v", err)
	}
	if env["CLAUDE_CONFIG_DIR"] != home.home || len(home.calls) != 1 || home.calls[0].SessionID != "mer-1" {
		t.Fatalf("controller env %v after %d home calls, want the LADO home", env, len(home.calls))
	}
}

// A live Chat switch starts its target on a copy of the source's launch; LADO
// rebuilds its parts of the copy for the target before the source stops.
func TestLadoChatSwitchTargetRebuildsLadoValuesForTheTarget(t *testing.T) {
	ctx := context.Background()
	m, st, _ := newChatManager(t, &recordingLauncher{})
	m.executable = func() (string, error) { return "/opt/ao/bin/ao", nil }
	seedExitedChatSession(st, "mer-1")

	// Without LADO's hooks the copy stays as it is.
	copied := ports.ChatControllerStart{Harness: domain.HarnessClaudeCode, SystemPrompt: "SOURCE", MCPServers: []ports.ChatMCPServerConfig{{Name: "ao"}}}
	if got, err := m.LadoChatSwitchTarget(ctx, "mer-1", copied); err != nil || !reflect.DeepEqual(got, copied) {
		t.Fatalf("without LADO = %+v, %v; want the copy unchanged", got, err)
	}

	source := &recordingLadoSource{}
	m.SetLadoPrompt(source.section)
	servers := &fakeLadoChatServers{}
	m.SetLadoChatServers(servers.servers)
	home := &fakeLadoHome{home: t.TempDir()}
	m.SetLadoSetupHome(home)
	prepared := 0
	fromCodex := ports.ChatControllerStart{
		Harness: domain.HarnessClaudeCode, SystemPrompt: "SOURCE",
		MCPServers: []ports.ChatMCPServerConfig{{Name: "ao"}, adoptedDocs},
		PrepareControllerEnv: func(context.Context, domain.SessionControllerOwner) (map[string]string, error) {
			prepared++
			return map[string]string{"SOURCE_ENV": "1"}, nil
		},
	}
	got, err := m.LadoChatSwitchTarget(ctx, "mer-1", fromCodex)
	if err != nil {
		t.Fatalf("LadoChatSwitchTarget: %v", err)
	}
	if asked := source.asked(); len(asked) != 1 || asked[0].harness != domain.HarnessClaudeCode || got.SystemPrompt == "SOURCE" {
		t.Fatalf("prompt %q after asking %+v, want the section rebuilt for Claude Code", got.SystemPrompt, asked)
	}
	if names := serverNames(got.MCPServers); !reflect.DeepEqual(names, []string{"ao"}) {
		t.Fatalf("servers %v, want AO's own without LADO's Codex servers", names)
	}
	env, err := got.PrepareControllerEnv(ctx, domain.SessionControllerOwner{})
	if err != nil {
		t.Fatalf("PrepareControllerEnv: %v", err)
	}
	if prepared != 1 || env["SOURCE_ENV"] != "1" || env["CLAUDE_CONFIG_DIR"] != home.home {
		t.Fatalf("env %v after %d source preparations, want the source's env on the LADO home", env, prepared)
	}

	// Back to Codex: LADO's servers again.
	toCodex := fromCodex
	toCodex.Harness = domain.HarnessCodex
	toCodex.MCPServers = []ports.ChatMCPServerConfig{{Name: "ao"}}
	got, err = m.LadoChatSwitchTarget(ctx, "mer-1", toCodex)
	if err != nil {
		t.Fatalf("LadoChatSwitchTarget to Codex: %v", err)
	}
	if names := serverNames(got.MCPServers); !reflect.DeepEqual(names, []string{"ao", "docs"}) {
		t.Fatalf("servers %v, want AO's and LADO's adopted one", names)
	}
}
