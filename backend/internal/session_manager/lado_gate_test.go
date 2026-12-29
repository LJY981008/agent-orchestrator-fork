package sessionmanager

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladogate"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopresence"
)

// recordingWorkGate records what the session manager asks the LADO gate and
// answers with the configured errors.
type recordingWorkGate struct {
	spawnErr     error
	sendErr      error
	executionErr error
	restoreErr   error
	configErr    error
	configModes  []domain.PermissionMode
	spawns       []ports.SpawnConfig
	sends        []ladoSendCall
	changes      []domain.SessionID
	restores     []domain.SessionID
	transferErr  error
	transfers    []domain.SessionID
}

type ladoSendCall struct {
	target domain.SessionID
	origin ports.SendOrigin
}

func (g *recordingWorkGate) AuthorizeSpawn(_ context.Context, cfg ports.SpawnConfig) error {
	g.spawns = append(g.spawns, cfg)
	return g.spawnErr
}

func (g *recordingWorkGate) AuthorizeSend(_ context.Context, target domain.SessionID, origin ports.SendOrigin) error {
	g.sends = append(g.sends, ladoSendCall{target: target, origin: origin})
	return g.sendErr
}

func (g *recordingWorkGate) ClampTurnSettings(_ context.Context, _ domain.SessionID, s ports.ChatTurnSettings) (ports.ChatTurnSettings, error) {
	return s, nil
}

func (g *recordingWorkGate) AuthorizeConfigMode(_ context.Context, _ domain.SessionID, mode domain.PermissionMode) error {
	g.configModes = append(g.configModes, mode)
	return g.configErr
}

func (g *recordingWorkGate) AuthorizeExecutionChange(_ context.Context, target domain.SessionID) error {
	g.changes = append(g.changes, target)
	return g.executionErr
}

func (g *recordingWorkGate) AuthorizeRestore(_ context.Context, target domain.SessionID) error {
	g.restores = append(g.restores, target)
	return g.restoreErr
}

func (g *recordingWorkGate) AuthorizeTransfer(_ context.Context, target domain.SessionID) error {
	g.transfers = append(g.transfers, target)
	return g.transferErr
}

func TestLadoSendOriginReadsTheDeliveryFacts(t *testing.T) {
	report := domain.WrapReportDelivery("report-batch:1", "Reports since your previous turn:")
	cases := []struct {
		name    string
		message string
		options ports.MessageDeliveryOptions
		want    ports.SendOrigin
	}{
		{"person", "make it blue", ports.MessageDeliveryOptions{AuthoredByUser: true}, ports.SendOriginHuman},
		{"another session", "make it blue", ports.MessageDeliveryOptions{SenderSessionID: "mer-orchestrator-1"}, ports.SendOriginSession},
		{"session that also claims a person", "make it blue", ports.MessageDeliveryOptions{SenderSessionID: "mer-orchestrator-1", AuthoredByUser: true}, ports.SendOriginSession},
		{"report relay", report, ports.MessageDeliveryOptions{}, ports.SendOriginCoordination},
		{"session sending a report envelope", report, ports.MessageDeliveryOptions{SenderSessionID: "mer-orchestrator-1"}, ports.SendOriginSession},
		{"no sender facts", "CI failed on your PR", ports.MessageDeliveryOptions{}, ports.SendOriginDaemon},
		{"LADO relay label only", domain.LadoRelayHeader, ports.MessageDeliveryOptions{SenderDisplayName: ladoRelayLabel}, ports.SendOriginDaemon},
		{"session that also carries LADO's label", "make it blue", ports.MessageDeliveryOptions{SenderSessionID: "mer-orchestrator-1", SenderDisplayName: ladoRelayLabel}, ports.SendOriginSession},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ladoSendOrigin(tc.message, tc.options); got != tc.want {
				t.Fatalf("ladoSendOrigin = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSpawnRefusedByTheWorkGateCreatesNothing(t *testing.T) {
	m, st, rt, ws := newManager()
	refusal := errors.New("refused by LADO")
	gate := &recordingWorkGate{spawnErr: refusal}
	m.SetWorkGate(gate)

	_, _, _, err := m.Spawn(ctx, ports.SpawnConfig{ProjectID: "mer", Kind: domain.KindWorker, Prompt: "build it"})
	if !errors.Is(err, refusal) {
		t.Fatalf("Spawn error = %v, want the gate's refusal", err)
	}
	if len(gate.spawns) != 1 || gate.spawns[0].ProjectID != "mer" || gate.spawns[0].Prompt != "build it" {
		t.Fatalf("gate saw %+v, want the caller's config", gate.spawns)
	}
	if len(st.sessions) != 0 || ws.createCount != 0 || rt.created != 0 {
		t.Fatalf("after a refusal: %d sessions, %d workspaces, %d runtimes; want none",
			len(st.sessions), ws.createCount, rt.created)
	}
}

func TestSpawnAllowedByTheWorkGateProceeds(t *testing.T) {
	m, st, _, _ := newManager()
	gate := &recordingWorkGate{}
	m.SetWorkGate(gate)

	rec, _, _, err := m.Spawn(ctx, ports.SpawnConfig{ProjectID: "mer", Kind: domain.KindWorker})
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if _, ok := st.sessions[rec.ID]; !ok || len(gate.spawns) != 1 {
		t.Fatalf("session stored = %v, gate calls = %d; want the session and one gate call", ok, len(gate.spawns))
	}
}

func TestSendRefusedByTheWorkGateDeliversNothing(t *testing.T) {
	st := newFakeStore()
	st.sessions["mer-1"] = pastStartupGate(domain.SessionRecord{ID: "mer-1", ProjectID: "mer", Kind: domain.KindWorker, Harness: "claude-code"})
	msg := &fakeMessenger{}
	m := newSendTestManager(t, fakeAgent{}, msg, st)
	refusal := errors.New("refused by LADO")
	gate := &recordingWorkGate{sendErr: refusal}
	m.SetWorkGate(gate)

	err := m.SendWithOptions(ctx, "mer-1", "rebase now", nil, ports.MessageDeliveryOptions{SenderSessionID: "mer-orchestrator-1"})
	if !errors.Is(err, refusal) {
		t.Fatalf("SendWithOptions error = %v, want the gate's refusal", err)
	}
	if len(msg.msgs) != 0 {
		t.Fatalf("delivered %q, want nothing", msg.msgs)
	}
	if want := []ladoSendCall{{target: "mer-1", origin: ports.SendOriginSession}}; !reflect.DeepEqual(gate.sends, want) {
		t.Fatalf("gate saw %+v, want %+v", gate.sends, want)
	}
}

// AO's own nudges about a pull request carry a client message id and take their
// own way in, which must ask the gate too (#214).
func TestTrackedDaemonSendAsksTheWorkGate(t *testing.T) {
	st := newFakeStore()
	st.sessions["mer-1"] = pastStartupGate(domain.SessionRecord{ID: "mer-1", ProjectID: "mer", Kind: domain.KindWorker, Harness: "claude-code"})
	msg := &fakeMessenger{}
	m := newSendTestManager(t, fakeAgent{}, msg, st)
	refusal := errors.New("refused by LADO")
	gate := &recordingWorkGate{sendErr: refusal}
	m.SetWorkGate(gate)

	if err := m.SendWithClientMessageID(ctx, "mer-1", "CI failed on your PR", "nudge-1"); !errors.Is(err, refusal) {
		t.Fatalf("SendWithClientMessageID error = %v, want the gate's refusal", err)
	}
	if len(msg.msgs) != 0 {
		t.Fatalf("delivered %q, want nothing", msg.msgs)
	}
	if want := []ladoSendCall{{target: "mer-1", origin: ports.SendOriginDaemon}}; !reflect.DeepEqual(gate.sends, want) {
		t.Fatalf("gate saw %+v, want %+v", gate.sends, want)
	}
}

// TestSendRefusedByTheWorkGateStagesNoAttachment proves the gate runs before
// the attachment is written into the target's workspace: the session has no
// workspace, so staging would fail with its own error first.
func TestSendRefusedByTheWorkGateStagesNoAttachment(t *testing.T) {
	st := newFakeStore()
	st.sessions["mer-1"] = pastStartupGate(domain.SessionRecord{ID: "mer-1", ProjectID: "mer", Kind: domain.KindWorker, Harness: "claude-code"})
	msg := &fakeMessenger{}
	m := newSendTestManager(t, fakeAgent{}, msg, st)
	refusal := errors.New("refused by LADO")
	m.SetWorkGate(&recordingWorkGate{sendErr: refusal})

	attachment := &ports.SpawnAttachment{Ext: ".png", Data: []byte("snapshot-bytes")}
	err := m.SendWithOptions(ctx, "mer-1", "look at this", attachment, ports.MessageDeliveryOptions{SenderSessionID: "mer-orchestrator-1"})
	if !errors.Is(err, refusal) {
		t.Fatalf("SendWithOptions error = %v, want the gate's refusal before staging", err)
	}
}

func TestSendTellsTheWorkGateWhoSent(t *testing.T) {
	st := newFakeStore()
	st.sessions["mer-1"] = pastStartupGate(domain.SessionRecord{ID: "mer-1", ProjectID: "mer", Kind: domain.KindWorker, Harness: "claude-code"})
	msg := &fakeMessenger{}
	m := newSendTestManager(t, fakeAgent{}, msg, st)
	gate := &recordingWorkGate{}
	m.SetWorkGate(gate)

	if err := m.Send(ctx, "mer-1", "CI failed on your PR", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if err := m.SendWithOptions(ctx, "mer-1", "make it blue", nil, ports.MessageDeliveryOptions{AuthoredByUser: true}); err != nil {
		t.Fatalf("SendWithOptions: %v", err)
	}
	want := []ladoSendCall{
		{target: "mer-1", origin: ports.SendOriginDaemon},
		{target: "mer-1", origin: ports.SendOriginHuman},
	}
	if !reflect.DeepEqual(gate.sends, want) {
		t.Fatalf("gate saw %+v, want %+v", gate.sends, want)
	}
	if len(msg.msgs) != 2 {
		t.Fatalf("delivered %d messages, want 2", len(msg.msgs))
	}
}

// ladoRelayLabel is the label LADO's relay delivers with.
const ladoRelayLabel = domain.LadoRelaySenderLabel

// ladoModeOn reads every project as in LADO mode.
type ladoModeOn struct{}

func (ladoModeOn) LadoProjectSettings(context.Context, domain.ProjectID) (domain.LadoProjectSettings, error) {
	return domain.LadoProjectSettings{LadoMode: true}, nil
}

// ladoSendRefusal reports whether err is the gate's LADO_SEND_REFUSED.
func ladoSendRefusal(err error) bool {
	var apiErr *apierr.Error
	return errors.As(err, &apiErr) && apiErr.Code == "LADO_SEND_REFUSED"
}

// LADO's relay of a developer's instruction sends with a display name and no
// sender session, so LADO's real gate lets it through as AO's own message. A
// session's message stays refused whatever label it carries: the label is
// presentation, never an authorship fact (docs/LJY-PRD/TDD.md §6.3).
func TestLadoRelayLabelPassesTheGateOnlyWithoutASenderSession(t *testing.T) {
	st := newFakeStore()
	st.sessions["mer-1"] = pastStartupGate(domain.SessionRecord{ID: "mer-1", ProjectID: "mer", Kind: domain.KindWorker, Harness: "claude-code"})
	msg := &fakeMessenger{}
	m := newSendTestManager(t, fakeAgent{}, msg, st)
	m.SetWorkGate(ladogate.New(ladoModeOn{}, st, nil, nil, nil))

	err := m.SendWithOptions(ctx, "mer-1", "rebase now", nil,
		ports.MessageDeliveryOptions{SenderSessionID: "mer-orchestrator-1", SenderDisplayName: ladoRelayLabel})
	if !ladoSendRefusal(err) {
		t.Fatalf("orchestrator send with LADO's label: error = %v, want LADO_SEND_REFUSED", err)
	}
	if len(msg.msgs) != 0 {
		t.Fatalf("delivered %q after a refusal, want nothing", msg.msgs)
	}

	err = m.SendWithOptions(ctx, "mer-1", domain.LadoRelayHeader+"\n\n후속 2건을 이어서 하세요.", nil,
		ports.MessageDeliveryOptions{SenderDisplayName: ladoRelayLabel})
	if err != nil {
		t.Fatalf("LADO relay: %v", err)
	}
	if len(msg.msgs) != 1 || !strings.Contains(msg.msgs[0], "후속 2건을 이어서 하세요.") {
		t.Fatalf("delivered %q, want the relayed instruction", msg.msgs)
	}
}

// ladoAuditSink takes the gate's audit events.
type ladoAuditSink struct{ events []domain.LadoAuditEvent }

func (s *ladoAuditSink) AppendLadoAuditEvent(_ context.Context, ev domain.LadoAuditEvent) (domain.LadoAuditEvent, error) {
	s.events = append(s.events, ev)
	return ev, nil
}

// The /send route's userAuthored message (#143): with LADO's real gate and
// its human input rule on, a person's message to a LADO worker is delivered
// only with the desktop app's origin proof on the request's context.
func TestUserAuthoredSendToALadoWorkerNeedsTheDesktopApp(t *testing.T) {
	st := newFakeStore()
	st.sessions["mer-1"] = pastStartupGate(domain.SessionRecord{ID: "mer-1", ProjectID: "mer", Kind: domain.KindWorker, Harness: "claude-code"})
	msg := &fakeMessenger{}
	m := newSendTestManager(t, fakeAgent{}, msg, st)
	gate := ladogate.New(ladoModeOn{}, st, nil, nil, nil)
	audit := &ladoAuditSink{}
	gate.SetHumanInput(audit)
	m.SetWorkGate(gate)
	person := ports.MessageDeliveryOptions{AuthoredByUser: true}

	missing := ladopresence.WithDesktop(ctx, ladopresence.DesktopOrigin{Reason: ladopresence.DesktopMissing, DirectSession: "mer-1"})
	err := m.SendWithOptions(missing, "mer-1", "make it blue", nil, person)
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || apiErr.Code != domain.LadoHumanInputRequiresApp {
		t.Fatalf("send without the proof = %v, want %s", err, domain.LadoHumanInputRequiresApp)
	}
	if len(msg.msgs) != 0 || len(audit.events) != 1 || audit.events[0].Action != domain.LadoHumanInputAuditRefused {
		t.Fatalf("delivered %q, audited %+v; want nothing delivered and one refusal", msg.msgs, audit.events)
	}

	verified := ladopresence.WithDesktop(ctx, ladopresence.DesktopOrigin{Verified: true, DirectSession: "mer-1"})
	if err := m.SendWithOptions(verified, "mer-1", "make it blue", nil, person); err != nil {
		t.Fatalf("send with the proof = %v", err)
	}
	if len(msg.msgs) != 1 || len(audit.events) != 1 {
		t.Fatalf("delivered %q, audited %d; want the message and no new audit", msg.msgs, len(audit.events))
	}
}

// A Chat worker gets the label with the message, so the timeline can show it.
func TestLadoRelayLabelReachesAChatWorker(t *testing.T) {
	launcher := &recordingLauncher{}
	m, st, _ := newChatManager(t, launcher)
	rec, _, _, err := m.Spawn(ctx, ports.SpawnConfig{
		ProjectID: chatTestProject, Kind: domain.KindWorker, Harness: domain.HarnessCodex,
		Prompt: "initial brief", RequestedMode: domain.SessionModeChat,
	})
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	m.SetWorkGate(ladogate.New(ladoModeOn{}, st, nil, nil, nil))

	err = m.SendWithOptions(ctx, rec.ID, "rebase now", nil,
		ports.MessageDeliveryOptions{SenderSessionID: "mer-orchestrator-1", SenderDisplayName: ladoRelayLabel})
	if !ladoSendRefusal(err) {
		t.Fatalf("orchestrator send with LADO's label: error = %v, want LADO_SEND_REFUSED", err)
	}
	if len(launcher.relayed) != 0 {
		t.Fatalf("relayed %q after a refusal, want nothing", launcher.relayed)
	}

	if err := m.SendWithOptions(ctx, rec.ID, "후속 2건을 이어서 하세요.", nil,
		ports.MessageDeliveryOptions{SenderDisplayName: ladoRelayLabel}); err != nil {
		t.Fatalf("LADO relay: %v", err)
	}
	if len(launcher.relayOptions) != 1 {
		t.Fatalf("relayed %d messages, want 1", len(launcher.relayOptions))
	}
	got := launcher.relayOptions[0]
	if got.SenderDisplayName != ladoRelayLabel || got.SenderSessionID != "" || got.AuthoredByUser {
		t.Fatalf("relay options = %+v, want LADO's label and no sender", got)
	}
}

// ladoSectionCall is one question the session manager asked the LADO prompt
// source.
type ladoSectionCall struct {
	kind      domain.SessionKind
	projectID domain.ProjectID
	sessionID domain.SessionID
	harness   domain.AgentHarness
}

// recordingLadoSource answers like LADO's prompt source: an orchestrator gets
// the project's section, which replaces AO's orchestrator role unless
// keepAORole is set, and a worker the rules text of its execution.
type recordingLadoSource struct {
	mu         sync.Mutex
	calls      []ladoSectionCall
	keepAORole bool
}

const (
	ladoOrchestratorSection = "## LADO project\n\nPlan, do not spawn."
	ladoWorkerSection       = "## LADO rules\n\nWrite commit messages in Korean."
)

func (s *recordingLadoSource) section(_ context.Context, kind domain.SessionKind, projectID domain.ProjectID, sessionID domain.SessionID, harness domain.AgentHarness) (domain.LadoStandingSection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, ladoSectionCall{kind: kind, projectID: projectID, sessionID: sessionID, harness: harness})
	if kind == domain.KindOrchestrator {
		return domain.LadoStandingSection{Text: ladoOrchestratorSection, ReplacesOrchestratorRole: !s.keepAORole}, nil
	}
	return domain.LadoStandingSection{Text: ladoWorkerSection}, nil
}

func (s *recordingLadoSource) asked() []ladoSectionCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]ladoSectionCall(nil), s.calls...)
}

func TestLadoPromptSectionComesFromTheSource(t *testing.T) {
	st := newFakeStore()
	lookPath := func(string) (string, error) { return "/bin/true", nil }
	m := New(Deps{Runtime: &fakeRuntime{}, Agents: singleAgent{agent: &recordingAgent{}}, Workspace: &fakeWorkspace{}, Store: st, Messenger: &fakeMessenger{}, Lifecycle: &fakeLCM{store: st}, LookPath: lookPath})
	source := &recordingLadoSource{}
	m.SetLadoPrompt(source.section)
	orchestrator, err := m.buildSystemPrompt(context.Background(), domain.KindOrchestrator, "mer", "mer-1", "", false)
	if err != nil {
		t.Fatalf("buildSystemPrompt: %v", err)
	}
	if !strings.Contains(orchestrator, ladoOrchestratorSection) || strings.Contains(orchestrator, ladoWorkerSection) {
		t.Fatalf("orchestrator prompt lacks its own LADO section:\n%s", orchestrator)
	}
	worker, err := m.buildSystemPrompt(context.Background(), domain.KindWorker, "mer", "mer-2", "", false)
	if err != nil {
		t.Fatalf("buildSystemPrompt: %v", err)
	}
	if !strings.Contains(worker, ladoWorkerSection) || strings.Contains(worker, ladoOrchestratorSection) {
		t.Fatalf("worker prompt lacks its own LADO section:\n%s", worker)
	}
	if _, err := m.buildSystemPrompt(context.Background(), domain.KindWorker, "", "scratch-1", "", false); err != nil {
		t.Fatalf("buildSystemPrompt without a project: %v", err)
	}
	// A session without a project is not asked, and no session row is read
	// here: the source reads it when its section depends on the harness.
	want := []ladoSectionCall{{domain.KindOrchestrator, "mer", "mer-1", ""}, {domain.KindWorker, "mer", "mer-2", ""}}
	if got := source.asked(); !reflect.DeepEqual(got, want) {
		t.Fatalf("asked %+v, want %+v", got, want)
	}
	m.SetLadoPrompt(func(context.Context, domain.SessionKind, domain.ProjectID, domain.SessionID, domain.AgentHarness) (domain.LadoStandingSection, error) {
		return domain.LadoStandingSection{}, errors.New("settings unreadable")
	})
	for _, kind := range []domain.SessionKind{domain.KindOrchestrator, domain.KindWorker} {
		if _, err := m.buildSystemPrompt(context.Background(), kind, "mer", "mer-1", "", false); err == nil {
			t.Fatalf("an unreadable LADO source must not silently drop the %s section", kind)
		}
	}
}

// TestWorkerSystemPromptAsksForTheLadoSection covers the worker paths LADO
// uses: the Chat spawn of an execution and the rebuild when it restores.
func TestWorkerSystemPromptAsksForTheLadoSection(t *testing.T) {
	launcher := &recordingLauncher{}
	m, _, _ := newChatManager(t, launcher)
	source := &recordingLadoSource{}
	m.SetLadoPrompt(source.section)

	rec, _, _, err := m.Spawn(context.Background(), ports.SpawnConfig{
		ProjectID: chatTestProject, Kind: domain.KindWorker, Harness: domain.HarnessCodex,
		Prompt: "implement the approved plan", RequestedMode: domain.SessionModeChat,
	})
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if len(launcher.started) != 1 || !strings.Contains(launcher.started[0].SystemPrompt, ladoWorkerSection) {
		t.Fatalf("Chat worker started with %d controllers; system prompt lacks the LADO section", len(launcher.started))
	}
	if want := []ladoSectionCall{{domain.KindWorker, chatTestProject, rec.ID, domain.HarnessCodex}}; !reflect.DeepEqual(source.asked(), want) {
		t.Fatalf("spawn asked %+v, want %+v", source.asked(), want)
	}

	st := newFakeStore()
	st.projects["mer"] = domain.ProjectRecord{ID: "mer", Config: testRoleAgents()}
	st.sessions["mer-7"] = domain.SessionRecord{
		ID: "mer-7", ProjectID: "mer", Kind: domain.KindWorker, IsTerminated: true,
		Metadata: domain.SessionMetadata{WorkspacePath: "/ws/mer-7", Branch: "b", AgentSessionID: "agent-x"},
	}
	agent := &recordingAgent{}
	lookPath := func(string) (string, error) { return "/bin/true", nil }
	restorer := New(Deps{Runtime: &fakeRuntime{}, Agents: singleAgent{agent: agent}, Workspace: &fakeWorkspace{}, Store: st, Messenger: &fakeMessenger{}, Lifecycle: &fakeLCM{store: st}, DataDir: t.TempDir(), LookPath: lookPath})
	restored := &recordingLadoSource{}
	restorer.SetLadoPrompt(restored.section)
	if _, err := restorer.RestoreWithMode(context.Background(), "mer-7"); err != nil {
		t.Fatalf("RestoreWithMode: %v", err)
	}
	if !strings.Contains(agent.lastRestore.SystemPrompt, ladoWorkerSection) {
		t.Fatalf("restore system prompt lacks the LADO section:\n%s", agent.lastRestore.SystemPrompt)
	}
	if want := []ladoSectionCall{{domain.KindWorker, "mer", "mer-7", ""}}; !reflect.DeepEqual(restored.asked(), want) {
		t.Fatalf("restore asked %+v, want %+v", restored.asked(), want)
	}
}

// TestOrchestratorSystemPromptKeepsTheLadoRole covers the paths that build a
// LADO project's orchestrator prompt: the Chat spawn, the Chat restore and
// resume-agent of its provider conversation, and the terminal restore. Each gets LADO's role and
// section, never AO's delegation rules (#51).
func TestOrchestratorSystemPromptKeepsTheLadoRole(t *testing.T) {
	launcher := &recordingLauncher{}
	m, st, _ := newChatManager(t, launcher)
	source := &recordingLadoSource{}
	m.SetLadoPrompt(source.section)

	if _, _, _, err := m.Spawn(context.Background(), ports.SpawnConfig{
		ProjectID: chatTestProject, Kind: domain.KindOrchestrator, Harness: domain.HarnessClaudeCode,
		RequestedMode: domain.SessionModeChat,
	}); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if len(launcher.started) != 1 {
		t.Fatalf("Chat orchestrator started %d controllers, want 1", len(launcher.started))
	}
	assertLadoOrchestratorPrompt(t, launcher.started[0].SystemPrompt)

	// The Chat resume of a stopped orchestrator's provider conversation.
	resume := domain.SessionRecord{
		ID: "mer-176", ProjectID: chatTestProject, Kind: domain.KindOrchestrator,
		Harness: domain.HarnessClaudeCode, Mode: domain.SessionModeChat,
		IsTerminated: true, Activity: domain.Activity{State: domain.ActivityExited},
		Metadata: domain.SessionMetadata{
			Branch: "main", WorkspacePath: "/ws/mer-176",
			ProviderConversationID: "lado-orchestrator-conversation-1",
		},
	}
	st.sessions[resume.ID] = resume
	if _, err := m.RestoreWithMode(context.Background(), resume.ID); err != nil {
		t.Fatalf("RestoreWithMode (Chat): %v", err)
	}
	resumed := launcher.started[len(launcher.started)-1]
	if resumed.ProviderConversationID != resume.Metadata.ProviderConversationID {
		t.Fatalf("Chat restore started provider %q, want the stored conversation", resumed.ProviderConversationID)
	}
	assertLadoOrchestratorPrompt(t, resumed.SystemPrompt)

	// A person's resume of the agent (POST .../resume-agent), the path that
	// loaded the 2026-11-04 recovery conversation.
	resume.ID, resume.Metadata.WorkspacePath, resume.IsTerminated = "mer-177", "/ws/mer-177", false
	st.sessions[resume.ID] = resume
	started := len(launcher.started)
	if _, err := m.ResumeAgentWithMode(context.Background(), resume.ID); err != nil {
		t.Fatalf("ResumeAgentWithMode (Chat): %v", err)
	}
	if len(launcher.started) != started+1 || launcher.started[started].ProviderConversationID != resume.Metadata.ProviderConversationID {
		t.Fatalf("resume-agent started %d controllers, want one for the stored conversation", len(launcher.started)-started)
	}
	assertLadoOrchestratorPrompt(t, launcher.started[started].SystemPrompt)

	// The terminal restore of a stopped orchestrator.
	terminal := newFakeStore()
	terminal.projects["mer"] = domain.ProjectRecord{ID: "mer", Config: testRoleAgents()}
	terminal.sessions["mer-9"] = domain.SessionRecord{
		ID: "mer-9", ProjectID: "mer", Kind: domain.KindOrchestrator, IsTerminated: true,
		Metadata: domain.SessionMetadata{WorkspacePath: "/ws/mer-9", Branch: "main", AgentSessionID: "agent-x"},
	}
	agent := &recordingAgent{}
	lookPath := func(string) (string, error) { return "/bin/true", nil }
	restorer := New(Deps{Runtime: &fakeRuntime{}, Agents: singleAgent{agent: agent}, Workspace: &fakeWorkspace{}, Store: terminal, Messenger: &fakeMessenger{}, Lifecycle: &fakeLCM{store: terminal}, DataDir: t.TempDir(), LookPath: lookPath})
	restorer.SetLadoPrompt((&recordingLadoSource{}).section)
	if _, err := restorer.RestoreWithMode(context.Background(), "mer-9"); err != nil {
		t.Fatalf("RestoreWithMode (terminal): %v", err)
	}
	assertLadoOrchestratorPrompt(t, agent.lastRestore.SystemPrompt)
}

func TestStartInterfaceTransitionAsksTheLadoGate(t *testing.T) {
	manager, store, _, _, log := newTransitionManager(t, domain.SessionModeTUI)
	refusal := errors.New("refused by LADO")
	gate := &recordingWorkGate{executionErr: refusal}
	manager.SetWorkGate(gate)

	_, err := manager.StartInterfaceTransition(context.Background(), "session-1", domain.SessionModeChat,
		domain.SessionInterfaceTransitionDrain, domain.SessionInterfaceTransitionHistoryStrict)
	if !errors.Is(err, refusal) {
		t.Fatalf("StartInterfaceTransition error = %v, want the gate's refusal", err)
	}
	if want := []domain.SessionID{"session-1"}; !reflect.DeepEqual(gate.changes, want) {
		t.Fatalf("gate saw %v, want %v", gate.changes, want)
	}
	store.mu.Lock()
	transitions := len(store.transitions)
	store.mu.Unlock()
	if transitions != 0 || len(*log) != 0 {
		t.Fatalf("after a refusal: %d transitions, steps %v; want none", transitions, *log)
	}
	if mode := store.sessions["session-1"].Mode; mode != domain.SessionModeTUI {
		t.Fatalf("mode after a refusal = %q, want tui", mode)
	}
}

// LADO's dispatcher resolves a worker's base through the session manager's
// workspace, as a spawn does.
func TestResolveDefaultBranchAsksTheWorkspace(t *testing.T) {
	st := newFakeStore()
	target := ports.WorkspaceDefaultBranch{Remote: "upstream", Branch: "release", BaseRef: "refs/remotes/upstream/release"}
	ws := &fakeWorkspace{resolved: map[string]ports.WorkspaceDefaultBranch{"/work/app": target}}
	m := New(Deps{Runtime: &fakeRuntime{}, Agents: singleAgent{agent: &recordingAgent{}}, Workspace: ws, Store: st, Messenger: &fakeMessenger{}, Lifecycle: &fakeLCM{store: st}})

	got, err := m.ResolveDefaultBranch(context.Background(), "/work/app", "upstream/release")
	if err != nil || got != target {
		t.Fatalf("ResolveDefaultBranch = %+v, %v; want %+v", got, err, target)
	}
	if want := []resolveDefaultBranchCall{{repoPath: "/work/app", configuredBranch: "upstream/release"}}; !reflect.DeepEqual(ws.resolves, want) {
		t.Fatalf("workspace asked %+v, want %+v", ws.resolves, want)
	}

	// A workspace that cannot resolve branches says so.
	plain := New(Deps{Runtime: &fakeRuntime{}, Agents: singleAgent{agent: &recordingAgent{}}, Workspace: struct{ ports.Workspace }{ws}, Store: st, Messenger: &fakeMessenger{}, Lifecycle: &fakeLCM{store: st}})
	if _, err := plain.ResolveDefaultBranch(context.Background(), "/work/app", ""); !errors.Is(err, ports.ErrWorkspaceDefaultBranchUnresolved) {
		t.Fatalf("ResolveDefaultBranch without the capability = %v, want ErrWorkspaceDefaultBranchUnresolved", err)
	}
}

// A person's restore and resume of a session ask the LADO gate first, and a
// refusal changes nothing.
func TestRestoreAsksTheLadoGate(t *testing.T) {
	st := newFakeStore()
	st.projects["mer"] = domain.ProjectRecord{ID: "mer", Config: testRoleAgents()}
	st.sessions["mer-7"] = domain.SessionRecord{
		ID: "mer-7", ProjectID: "mer", Kind: domain.KindWorker, IsTerminated: true,
		Metadata: domain.SessionMetadata{WorkspacePath: "/ws/mer-7", Branch: "b", AgentSessionID: "agent-x"},
	}
	agent := &recordingAgent{}
	lookPath := func(string) (string, error) { return "/bin/true", nil }
	m := New(Deps{Runtime: &fakeRuntime{}, Agents: singleAgent{agent: agent}, Workspace: &fakeWorkspace{}, Store: st, Messenger: &fakeMessenger{}, Lifecycle: &fakeLCM{store: st}, DataDir: t.TempDir(), LookPath: lookPath})
	refusal := errors.New("refused by LADO")
	gate := &recordingWorkGate{restoreErr: refusal}
	m.SetWorkGate(gate)

	if _, err := m.RestoreWithMode(context.Background(), "mer-7"); !errors.Is(err, refusal) {
		t.Fatalf("RestoreWithMode error = %v, want the gate's refusal", err)
	}
	if _, err := m.ResumeAgentWithMode(context.Background(), "mer-7"); !errors.Is(err, refusal) {
		t.Fatalf("ResumeAgentWithMode error = %v, want the gate's refusal", err)
	}
	if want := []domain.SessionID{"mer-7", "mer-7"}; !reflect.DeepEqual(gate.restores, want) {
		t.Fatalf("gate saw %v, want %v", gate.restores, want)
	}
	if agent.restoreCalls != 0 || !st.sessions["mer-7"].IsTerminated {
		t.Fatalf("after the refusals: %d agent restores, terminated %v; want none and still terminated", agent.restoreCalls, st.sessions["mer-7"].IsTerminated)
	}

	// The gate lets other sessions restore.
	gate.restoreErr = nil
	if _, err := m.RestoreWithMode(context.Background(), "mer-7"); err != nil || agent.restoreCalls != 1 {
		t.Fatalf("RestoreWithMode = %v after %d agent restores, want a restore", err, agent.restoreCalls)
	}
}

// A restore onto another model (upstream #9403) is an execution change: a
// LADO refusal comes back as it is and leaves the session terminated on its
// saved model. A pick that keeps the model or changes only the effort does
// not ask.
func TestRestoreOnAnotherModelAsksTheLadoGate(t *testing.T) {
	ctx := context.Background()
	f := newTerminatedSession(t, domain.SessionModeTUI)
	refusal := errors.New("LADO_EXECUTION_FIXED")
	gate := &recordingWorkGate{executionErr: refusal}
	f.manager.SetWorkGate(gate)

	if _, err := f.manager.RestoreWithSettings(ctx, f.rec.ID, RestoreSettings{Model: "opus"}); !errors.Is(err, refusal) {
		t.Fatalf("restore on another model err = %v, want the gate's refusal", err)
	}
	if want := []domain.SessionID{f.rec.ID}; !reflect.DeepEqual(gate.changes, want) {
		t.Fatalf("gate execution changes = %v, want %v", gate.changes, want)
	}
	if _, _, ok := f.launched(t, domain.SessionModeTUI); ok {
		t.Fatal("a refused restore launched the agent")
	}
	stored, _, err := f.store.GetSession(ctx, f.rec.ID)
	if err != nil || !stored.IsTerminated || stored.Metadata.Model != "fable" || stored.Metadata.Effort != "high" {
		t.Fatalf("after the refusal: err=%v terminated=%t model=%q effort=%q; want terminated on fable high", err, stored.IsTerminated, stored.Metadata.Model, stored.Metadata.Effort)
	}

	// The same model in another case and an effort-only pick do not ask.
	for _, picks := range []RestoreSettings{{Model: "FABLE"}, {Effort: "low"}} {
		gate.changes = nil
		f := newTerminatedSession(t, domain.SessionModeTUI)
		f.manager.SetWorkGate(gate)
		if _, err := f.manager.RestoreWithSettings(ctx, f.rec.ID, picks); err != nil {
			t.Fatalf("restore %+v: %v", picks, err)
		}
		if len(gate.changes) != 0 {
			t.Fatalf("restore %+v asked the gate for an execution change: %v", picks, gate.changes)
		}
		if _, _, ok := f.launched(t, domain.SessionModeTUI); !ok {
			t.Fatalf("restore %+v did not launch the agent", picks)
		}
	}
}

// ladoSettingsDefaults is Settings with an app-wide mode (#11698) and a saved
// model (#11664) for Claude Code.
type ladoSettingsDefaults struct{}

func (ladoSettingsDefaults) DefaultSessionMode(context.Context) domain.SessionMode {
	return domain.SessionModeTUI
}

func (ladoSettingsDefaults) DefaultPermissions(context.Context, domain.AgentHarness) domain.PermissionMode {
	return domain.PermissionModeBypassPermissions
}

func (ladoSettingsDefaults) HarnessDefault(context.Context, domain.AgentHarness) domain.HarnessDefault {
	return domain.HarnessDefault{DefaultModel: "claude-saved", DefaultEffort: "max"}
}

func (ladoSettingsDefaults) StandaloneDefault(context.Context) domain.StandaloneDefault {
	return domain.StandaloneDefault{}
}

func TestLadoSpawnKeepsItsModeAndModelOverSettingsDefaults(t *testing.T) {
	for _, tc := range []struct {
		name, request, wantModel, wantEffort string
		permissions, want                    domain.PermissionMode
	}{
		{name: "AO session takes Settings", want: domain.PermissionModeBypassPermissions, wantModel: "claude-saved", wantEffort: "max"},
		{name: "LADO keeps the ceiling it resolved", request: domain.LadoClientRequestID("entry", 1), permissions: domain.PermissionModeAuto, want: domain.PermissionModeAuto},
		{name: "LADO without a mode starts in Auto as before", request: domain.LadoClientRequestID("entry", 2), want: domain.PermissionModeAuto},
		{name: "LADO plan worker on the agent's model", request: domain.LadoPlanWorkerClientRequestID("req", domain.LadoPlanRoleDesigner, 1), permissions: domain.PermissionModeAcceptEdits, want: domain.PermissionModeAcceptEdits},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, rt, _ := newManager()
			m.defaults = ladoSettingsDefaults{}
			m.modelCatalog = &refreshCountingCatalog{catalog: ports.AgentModelCatalog{Models: []ports.AgentModelInfo{{ID: "claude-saved", Efforts: []string{"max"}}}}}
			rec, _, _, err := m.Spawn(ctx, ports.SpawnConfig{
				ProjectID: "mer", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, ClientRequestID: tc.request,
				AgentConfig: ports.AgentConfig{Permissions: tc.permissions},
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := rt.lastCfg.Env[EnvPermissionMode]; got != string(tc.want) || rec.Metadata.Permissions != tc.want {
				t.Fatalf("launched in %q, saved %q; want %q", got, rec.Metadata.Permissions, tc.want)
			}
			if rec.Metadata.Model != tc.wantModel || rec.Metadata.Effort != tc.wantEffort {
				t.Fatalf("model %q effort %q, want %q %q", rec.Metadata.Model, rec.Metadata.Effort, tc.wantModel, tc.wantEffort)
			}
		})
	}
}

func TestLadoGateKeepsAPreparedTaskFromStartingItsAgentEarly(t *testing.T) {
	m, st, launcher, token := newTaskAgentManager(t)
	gate := &recordingWorkGate{spawnErr: apierr.Conflict("LADO_TASK_REQUIRED", "refused", nil)}
	m.SetWorkGate(gate)

	m.StartTaskAgent(token, asyncChatSpawnConfig(""))
	if len(launcher.started) != 0 || st.sessions[domain.SessionID(token)].Metadata.ControllerGeneration != "" {
		t.Fatalf("early agent started %d times in a refused project", len(launcher.started))
	}
	if len(gate.spawns) != 1 || gate.spawns[0].ProjectID != chatTestProject {
		t.Fatalf("gate saw spawns %+v, want one for %s", gate.spawns, chatTestProject)
	}
	m.StopTaskAgent(token)

	gate.spawnErr = nil
	m.StartTaskAgent(token, asyncChatSpawnConfig(""))
	if len(launcher.started) != 1 {
		t.Fatalf("early agent started %d times once the gate allows it, want 1", len(launcher.started))
	}
}

// The sweep after a desktop quit (#10008) restarts a session through the gate
// a person's restore asks: a LADO session its execution keeps stopped stays
// stopped and loses its marker.
func TestLadoGateKeepsTheResumeAfterQuitSweepFromRestartingAStoppedSession(t *testing.T) {
	runtime := &fakeRuntime{aliveByHandle: map[string]bool{"pane-mer-1": true}}
	agent := supervisedLaunchAgent{launchArgvAgent{argv: []string{"codex", "resume", "agent-x"}}}
	m, st, _ := newExitedResumeManagerWith(t, runtime, agent, &fakeMessenger{})
	gate := &recordingWorkGate{restoreErr: errors.New("LADO_EXECUTION_FIXED")}
	m.SetWorkGate(gate)
	if err := m.noteResumeAfterQuit("mer-1"); err != nil {
		t.Fatal(err)
	}
	if err := m.ResumeAfterQuit(ctx); err != nil {
		t.Fatal(err)
	}
	if runtime.created != 0 || st.sessions["mer-1"].Activity.State != domain.ActivityExited || resumeMarked(t, m, "mer-1") {
		t.Fatalf("created=%d state=%q marker=%v; want it left stopped", runtime.created, st.sessions["mer-1"].Activity.State, resumeMarked(t, m, "mer-1"))
	}
	if len(gate.restores) != 1 || gate.restores[0] != "mer-1" {
		t.Fatalf("gate restores = %v", gate.restores)
	}

	gate.restoreErr = nil
	if err := m.noteResumeAfterQuit("mer-1"); err != nil {
		t.Fatal(err)
	}
	if err := m.ResumeAfterQuit(ctx); err != nil {
		t.Fatal(err)
	}
	if st.sessions["mer-1"].Activity.State != domain.ActivityIdle {
		t.Fatalf("allowed sweep left the agent %q", st.sessions["mer-1"].Activity.State)
	}
}
