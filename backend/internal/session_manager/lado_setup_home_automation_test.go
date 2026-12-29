package sessionmanager

// LADO fork: the launch environment of an automation session in a project in
// LADO mode, read-only (issue #135) or worker (issue #164),
// lado_readonly_automation.go.

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	claudeagent "github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/claudecode"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladogate"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// launchingWorkGate is a gate that answers LaunchLadoAutomation from its
// maps and records each launch it was asked for.
type launchingWorkGate struct {
	recordingWorkGate
	readOnly   map[domain.SessionID]bool
	worker     map[domain.SessionID]bool
	allowances map[domain.SessionID][]domain.LadoAutomationAllowance
	launches   []domain.SessionID
	err        error
}

// launchingWorkGate must keep the session manager's optional launcher
// interface, which is asserted at run time.
var _ ladoAutomationLauncher = (*launchingWorkGate)(nil)

func (g *launchingWorkGate) LaunchLadoAutomation(_ context.Context, id domain.SessionID) (domain.LadoAutomationAccess, []domain.LadoAutomationAllowance, bool, error) {
	if g.err != nil {
		return "", nil, false, g.err
	}
	if g.worker[id] {
		g.launches = append(g.launches, id)
		return domain.LadoAutomationWorker, nil, true, nil
	}
	if !g.readOnly[id] {
		return "", nil, false, nil
	}
	g.launches = append(g.launches, id)
	return domain.LadoAutomationReadOnly, g.allowances[id], true, nil
}

var ladoAutomationMarks = []string{
	domain.LadoReadOnlyAutomationEnv, domain.LadoAutomationArtifactDirEnv, domain.LadoAutomationAllowancesEnv, domain.LadoWorkerAutomationEnv,
}

// A read-only automation's Claude Code launch is marked, with its artifact
// folder and its allowances as JSON ("[]" by default), even when LADO manages
// no Claude setup, Chrome or launch values for it; any other session loses
// automation marks it inherited, and without a gate nothing changes.
func TestApplyLadoSetupHomeMarksReadOnlyAutomations(t *testing.T) {
	ctx := context.Background()
	claude := claudeagent.New()
	st := newFakeStore()
	for _, id := range []domain.SessionID{"auto-1", "auto-2", "auto-w", "s-1"} {
		st.sessions[id] = domain.SessionRecord{ID: id, ProjectID: "mer", Kind: domain.KindWorker}
	}
	dataDir := t.TempDir()
	m := New(Deps{Store: st, DataDir: dataDir, Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: fakeAgent{}}})
	list := []domain.LadoAutomationAllowance{
		{Kind: domain.LadoAllowanceCommand, Value: "psql -X -h db.internal -U readonly app"},
		{Kind: domain.LadoAllowanceTool, Value: "mcp__claude-in-chrome__read_page"},
	}
	inherited := func() map[string]string {
		return map[string]string{
			"PATH":                              "/bin",
			domain.LadoKnowledgeGardenerEnv:     "1",
			domain.LadoReadOnlyAutomationEnv:    "1",
			domain.LadoAutomationAllowancesEnv:  `[{"kind":"command","value":"git push"}]`,
			domain.LadoAutomationArtifactDirEnv: "/elsewhere",
			domain.LadoWorkerAutomationEnv:      "1",
			domain.LadoSelfAnalystEnv:           "1",
		}
	}

	// No gate: nothing changes.
	env := inherited()
	if err := m.applyLadoSetupHome(ctx, claude, "auto-1", env); err != nil {
		t.Fatal(err)
	}
	if env[domain.LadoAutomationArtifactDirEnv] != "/elsewhere" || env[domain.LadoPlanWorkerEnv] != "" {
		t.Fatalf("env without a gate = %v, want it as it was", env)
	}

	gate := &launchingWorkGate{
		readOnly:   map[domain.SessionID]bool{"auto-1": true, "auto-2": true},
		worker:     map[domain.SessionID]bool{"auto-w": true},
		allowances: map[domain.SessionID][]domain.LadoAutomationAllowance{"auto-1": list},
	}
	m.SetWorkGate(gate)
	if m.ladoSetupHome != nil || m.ladoClaudeChrome != nil || m.ladoLaunchValues != nil {
		t.Fatal("the test needs a manager with no LADO setup home, Chrome or launch values")
	}

	// A terminal launch: prepareWorkspace marks the environment first.
	env = inherited()
	if err := m.prepareWorkspace(ctx, claude, "auto-1", t.TempDir(), "", "", ports.AgentConfig{}, env, workspaceRestoreContext{}, false); err != nil {
		t.Fatalf("prepareWorkspace: %v", err)
	}
	wantJSON, _ := json.Marshal(list)
	want := map[string]string{
		domain.LadoPlanWorkerEnv:            "1",
		domain.LadoReadOnlyAutomationEnv:    "1",
		domain.LadoAutomationArtifactDirEnv: m.artifactDir("auto-1"),
		domain.LadoAutomationAllowancesEnv:  string(wantJSON),
	}
	if want[domain.LadoAutomationArtifactDirEnv] == "" {
		t.Fatal("no artifact folder for the session")
	}
	for key, value := range want {
		if env[key] != value {
			t.Errorf("auto-1 %s = %q, want %q", key, env[key], value)
		}
	}
	if _, ok := env[domain.LadoKnowledgeGardenerEnv]; ok {
		t.Error("auto-1 kept the gardener mark")
	}
	if _, ok := env[domain.LadoSelfAnalystEnv]; ok {
		t.Error("auto-1 kept the self-watch analyst mark")
	}
	if _, ok := env[domain.LadoWorkerAutomationEnv]; ok {
		t.Error("the read-only auto-1 kept the worker automation mark")
	}

	// Issue #164: a worker automation gets its own mark and loses every
	// read-only mark, the plan worker's included.
	env = inherited()
	env[domain.LadoPlanWorkerEnv] = "1"
	if err := m.applyLadoSetupHome(ctx, claude, "auto-w", env); err != nil {
		t.Fatal(err)
	}
	if env[domain.LadoWorkerAutomationEnv] != "1" {
		t.Errorf("auto-w %s = %q, want 1", domain.LadoWorkerAutomationEnv, env[domain.LadoWorkerAutomationEnv])
	}
	for _, key := range []string{domain.LadoPlanWorkerEnv, domain.LadoReadOnlyAutomationEnv, domain.LadoAutomationArtifactDirEnv,
		domain.LadoAutomationAllowancesEnv, domain.LadoKnowledgeGardenerEnv, domain.LadoSelfAnalystEnv} {
		if _, ok := env[key]; ok {
			t.Errorf("auto-w kept %s", key)
		}
	}

	// No allowances: [].
	env = inherited()
	if err := m.applyLadoSetupHome(ctx, claude, "auto-2", env); err != nil {
		t.Fatal(err)
	}
	if env[domain.LadoAutomationAllowancesEnv] != "[]" || env[domain.LadoReadOnlyAutomationEnv] != "1" {
		t.Fatalf("auto-2 env = %v, want the marks with []", env)
	}

	// Another session loses inherited automation marks.
	env = inherited()
	if err := m.applyLadoSetupHome(ctx, claude, "s-1", env); err != nil {
		t.Fatal(err)
	}
	for _, key := range ladoAutomationMarks {
		if _, ok := env[key]; ok {
			t.Errorf("s-1 kept %s", key)
		}
	}
	if env[domain.LadoPlanWorkerEnv] != "" {
		t.Errorf("s-1 got %s", domain.LadoPlanWorkerEnv)
	}
	if len(gate.launches) != 3 || gate.launches[0] != "auto-1" || gate.launches[1] != "auto-w" || gate.launches[2] != "auto-2" {
		t.Fatalf("launches %v, want auto-1, auto-w then auto-2", gate.launches)
	}

	// A gate that cannot tell fails the launch instead of leaving the
	// session unmarked.
	gate.err = errors.New("database is locked")
	env = inherited()
	if err := m.applyLadoSetupHome(ctx, claude, "auto-1", env); err == nil {
		t.Fatal("applyLadoSetupHome went on although the gate could not tell whether the session is a read-only automation")
	}
	gate.err = nil

	// Other agents never reach the marks.
	env = map[string]string{}
	if err := m.applyLadoSetupHome(ctx, fakeAgent{}, "auto-1", env); err != nil || len(env) != 0 {
		t.Fatalf("Codex launch env = %v (%v), want no marks", env, err)
	}
}

// seedLadoAutomationChat seeds an exited Chat worker session automation run
// run of automation auto of project, ready to resume.
func seedLadoAutomationChat(t *testing.T, store *sqlite.Store, project domain.ProjectID, auto domain.AutomationID, run domain.AutomationRunID, workspace string, now time.Time) domain.SessionRecord {
	t.Helper()
	ctx := context.Background()
	if _, err := store.CreateAutomation(ctx, domain.Automation{
		ID: auto, ProjectID: project, DisplayName: "Morning check", Prompt: "Report", Kind: domain.KindWorker,
		RRuleText: "FREQ=DAILY", Timezone: "UTC", Enabled: true, NextRunAt: now.Add(24 * time.Hour), CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("create automation: %v", err)
	}
	if _, _, err := store.CreateAutomationRun(ctx, domain.AutomationRun{
		ID: run, AutomationID: auto, ScheduledFor: now, Status: domain.AutomationRunPending, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("create run: %v", err)
	}
	created, _, err := store.CreateAutomationSession(ctx, domain.SessionRecord{
		ProjectID: project, Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, Mode: domain.SessionModeChat,
		AutomationRunID: &run,
		Metadata: domain.SessionMetadata{
			WorkspacePath: workspace, Branch: "ao/session",
			ProviderConversationID: "92fadfcb-3d31-4dd6-93c1-097bf823cc19", ControllerGeneration: "chat-generation",
		},
		Activity:      domain.Activity{State: domain.ActivityExited, LastActivityAt: now},
		FirstSignalAt: now, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create automation session: %v", err)
	}
	if _, err := store.CreateConversation(ctx, "conversation-"+string(created.ID), domain.ConversationScopeSession, project, created.ID, now); err != nil {
		t.Fatal(err)
	}
	return created
}

// A Chat automation worker of a project in LADO mode resumes with the marks
// on its controller's environment and its launch recorded with the stored
// allowances' sha256, through the real gate and store, with no LADO setup
// home, Chrome or launch values; one of a project without LADO mode gets
// neither marks nor a record.
func TestChatResumeOfAReadOnlyAutomationIsMarkedAndRecorded(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	ctx := context.Background()
	store := sqlitetest.MustOpenAt(t, t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)
	for _, id := range []string{"lado", "plain"} {
		if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: id, Path: t.TempDir()}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.SetLadoMode(ctx, "lado", true, now); err != nil {
		t.Fatal(err)
	}
	ladoSession := seedLadoAutomationChat(t, store, "lado", "auto-1", "run-1", t.TempDir(), now)
	plainSession := seedLadoAutomationChat(t, store, "plain", "auto-2", "run-2", t.TempDir(), now)
	workerSession := seedLadoAutomationChat(t, store, "lado", "auto-3", "run-3", t.TempDir(), now)
	workerProof := &domain.LadoPresenceProof{Nonce: "nonce-w", Action: domain.LadoPresenceAutomationAccess, SubjectID: "auto-3", ExpiresAt: now.Add(time.Minute), UsedAt: now}
	if _, err := store.SetLadoAutomationAccess(ctx, "auto-3", domain.LadoAutomationWorker, workerProof, domain.LadoAuditEvent{Actor: "human", At: now}); err != nil {
		t.Fatalf("SetLadoAutomationAccess: %v", err)
	}
	list := []domain.LadoAutomationAllowance{{Kind: domain.LadoAllowanceHTTPGet, Value: "https://api.example.com/v1/"}}
	proof := domain.LadoPresenceProof{Nonce: "nonce-1", Action: domain.LadoPresenceAutomationAllowances, SubjectID: "auto-1", ExpiresAt: now.Add(time.Minute), UsedAt: now}
	if err := store.SetLadoAutomationAllowances(ctx, "auto-1", list, domain.LadoAutomationAllowancesSHA256(nil), proof, domain.LadoAuditEvent{Actor: "human", At: now}, now); err != nil {
		t.Fatalf("SetLadoAutomationAllowances: %v", err)
	}

	gate := ladogate.New(store, store, store, store, store)
	gate.SetAutomations(store)
	gate.SetProjects(store)
	launcher := &recordingLauncher{}
	manager := New(Deps{
		Runtime: &fakeRuntime{}, Agents: singleAgent{agent: claudeagent.New()}, Workspace: &fakeWorkspace{},
		Store: store, Messenger: &fakeMessenger{}, Chat: launcher, DataDir: t.TempDir(),
		Lifecycle: &sqliteTransitionLifecycle{store: store},
		LookPath:  func(string) (string, error) { return "/bin/true", nil },
	})
	manager.SetWorkGate(gate)

	if _, err := manager.ResumeAgentWithMode(ctx, ladoSession.ID); err != nil {
		t.Fatalf("ResumeAgentWithMode(lado): %v", err)
	}
	if len(launcher.started) != 1 {
		t.Fatalf("started %d controllers, want 1", len(launcher.started))
	}
	env := launcher.started[0].Env
	wantJSON, _ := json.Marshal(list)
	if env[domain.LadoPlanWorkerEnv] != "1" || env[domain.LadoReadOnlyAutomationEnv] != "1" ||
		env[domain.LadoAutomationArtifactDirEnv] != manager.artifactDir(ladoSession.ID) || env[domain.LadoAutomationAllowancesEnv] != string(wantJSON) {
		t.Fatalf("controller env marks = %q %q %q %q", env[domain.LadoPlanWorkerEnv], env[domain.LadoReadOnlyAutomationEnv],
			env[domain.LadoAutomationArtifactDirEnv], env[domain.LadoAutomationAllowancesEnv])
	}
	launch, found, err := store.LadoAutomationLaunch(ctx, ladoSession.ID)
	if err != nil || !found || launch.AutomationID != "auto-1" || launch.AllowancesSHA256 != domain.LadoAutomationAllowancesSHA256(list) {
		t.Fatalf("launch record = %+v, %v, %v; want auto-1 with the list's sha256", launch, found, err)
	}
	if !gate.ContinuableAutomationSession(ctx, ladoSession.ID) {
		t.Fatal("the recorded session is not continuable")
	}
	if env[domain.LadoWorkerAutomationEnv] != "" {
		t.Fatal("the read-only session got the worker automation mark")
	}

	// Issue #164: a worker automation resumes with its own mark alone and
	// its launch recorded as worker.
	if _, err := manager.ResumeAgentWithMode(ctx, workerSession.ID); err != nil {
		t.Fatalf("ResumeAgentWithMode(worker): %v", err)
	}
	env = launcher.started[len(launcher.started)-1].Env
	if env[domain.LadoWorkerAutomationEnv] != "1" {
		t.Fatalf("worker controller env %s = %q, want 1", domain.LadoWorkerAutomationEnv, env[domain.LadoWorkerAutomationEnv])
	}
	for _, key := range []string{domain.LadoPlanWorkerEnv, domain.LadoReadOnlyAutomationEnv, domain.LadoAutomationAllowancesEnv, domain.LadoAutomationArtifactDirEnv} {
		if _, ok := env[key]; ok {
			t.Errorf("worker automation got %s", key)
		}
	}
	if launch, found, err := store.LadoAutomationLaunch(ctx, workerSession.ID); err != nil || !found || launch.Access != domain.LadoAutomationWorker {
		t.Fatalf("worker launch record = %+v, %v, %v; want worker", launch, found, err)
	}
	if gate.ReadOnlySession(ctx, workerSession.ID) {
		t.Fatal("the worker automation session is read-only")
	}

	if _, err := manager.ResumeAgentWithMode(ctx, plainSession.ID); err != nil {
		t.Fatalf("ResumeAgentWithMode(plain): %v", err)
	}
	env = launcher.started[len(launcher.started)-1].Env
	for _, key := range append([]string{domain.LadoPlanWorkerEnv}, ladoAutomationMarks...) {
		if _, ok := env[key]; ok {
			t.Errorf("automation outside LADO mode got %s", key)
		}
	}
	if _, found, err := store.LadoAutomationLaunch(ctx, plainSession.ID); err != nil || found {
		t.Fatalf("launch record outside LADO mode = %v, %v; want none", found, err)
	}
}
