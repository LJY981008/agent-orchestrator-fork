package chat_test

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/caller"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	chatsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/chat"
)

// ladoRecordingGate records what the chat service asks the LADO gate. It
// answers every send with err and every approval mode with modeErr, and caps
// every turn's approval at capTo when that is set.
type ladoRecordingGate struct {
	err      error
	origins  []ports.SendOrigin
	capTo    domain.PermissionMode
	clampErr error
	turns    []ports.ChatTurnSettings
	modeErr  error
	modes    []domain.PermissionMode
	// changeErr answers every execution change, which changes records.
	changeErr error
	changes   []domain.SessionID
}

func (g *ladoRecordingGate) AuthorizeSpawn(context.Context, ports.SpawnConfig) error { return nil }

func (g *ladoRecordingGate) AuthorizeSend(_ context.Context, _ domain.SessionID, origin ports.SendOrigin) error {
	g.origins = append(g.origins, origin)
	return g.err
}

func (g *ladoRecordingGate) ClampTurnSettings(_ context.Context, _ domain.SessionID, s ports.ChatTurnSettings) (ports.ChatTurnSettings, error) {
	g.turns = append(g.turns, s)
	if g.clampErr != nil {
		return ports.ChatTurnSettings{}, g.clampErr
	}
	if g.capTo != "" {
		s.Approval = g.capTo
	}
	return s, nil
}

func (g *ladoRecordingGate) AuthorizeConfigMode(_ context.Context, _ domain.SessionID, mode domain.PermissionMode) error {
	g.modes = append(g.modes, mode)
	return g.modeErr
}

func (g *ladoRecordingGate) AuthorizeExecutionChange(_ context.Context, target domain.SessionID) error {
	g.changes = append(g.changes, target)
	return g.changeErr
}

func (g *ladoRecordingGate) AuthorizeRestore(context.Context, domain.SessionID) error {
	return nil
}

func (g *ladoRecordingGate) AuthorizeTransfer(context.Context, domain.SessionID) error {
	return nil
}

func TestLadoGateRefusesAnotherSessionsMessageBeforeDelivery(t *testing.T) {
	refusal := errors.New("refused by LADO")
	// The conversation routes mark every request human and carry the CLI's
	// sender separately (httpd/controllers/conversation_steer.go).
	fromOrchestrator := ports.ChatUserMessage{
		Text: "rebase now", ClientMessageID: "lado-1", Origin: domain.MessageOriginHuman,
		SenderSessionID: "p1-orchestrator-1",
	}
	paths := []struct {
		name    string
		deliver func(*harness) error
	}{
		{"send", func(h *harness) error {
			_, err := h.svc.Send(context.Background(), testSession, fromOrchestrator)
			return err
		}},
		{"steer", func(h *harness) error {
			_, err := h.svc.Steer(context.Background(), testSession, fromOrchestrator)
			return err
		}},
		{"steer or send", func(h *harness) error {
			_, err := h.svc.SteerOrSend(context.Background(), testSession, fromOrchestrator, false)
			return err
		}},
	}
	for _, path := range paths {
		t.Run(path.name, func(t *testing.T) {
			h := newHarness(t)
			gate := &ladoRecordingGate{err: refusal}
			h.svc.SetWorkGate(gate)

			if err := path.deliver(h); !errors.Is(err, refusal) {
				t.Fatalf("error = %v, want the gate's refusal", err)
			}
			if want := []ports.SendOrigin{ports.SendOriginSession}; !reflect.DeepEqual(gate.origins, want) {
				t.Fatalf("gate saw %v, want %v", gate.origins, want)
			}
			if calls := h.conv.sendCallCount(); calls != 0 {
				t.Fatalf("provider received %d sends, want none", calls)
			}
		})
	}
}

func TestLadoGateLeavesSteerRecoveryAlone(t *testing.T) {
	h := newHarness(t)
	refusal := errors.New("refused by LADO")
	gate := &ladoRecordingGate{err: refusal}
	h.svc.SetWorkGate(gate)

	_, err := h.svc.SteerOrSend(context.Background(), testSession,
		ports.ChatUserMessage{ClientMessageID: "never-delivered"}, true)
	if errors.Is(err, refusal) || len(gate.origins) != 0 {
		t.Fatalf("recover-only: error %v, gate calls %v; want no gate call", err, gate.origins)
	}
}

func TestLadoGateLetsAPersonsMessageThrough(t *testing.T) {
	h := newHarness(t)
	gate := &ladoRecordingGate{}
	h.svc.SetWorkGate(gate)

	if _, err := h.svc.Send(context.Background(), testSession, ports.ChatUserMessage{
		Text: "make it blue", ClientMessageID: "c1", Origin: domain.MessageOriginHuman,
	}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if want := []ports.SendOrigin{ports.SendOriginHuman}; !reflect.DeepEqual(gate.origins, want) {
		t.Fatalf("gate saw %v, want %v", gate.origins, want)
	}
}

func TestSetTurnSettingsUsesTheLadoCap(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	gate := &ladoRecordingGate{capTo: domain.PermissionModeAuto}
	h.svc.SetWorkGate(gate)

	got, err := h.svc.SetTurnSettings(ctx, testSession, domain.ConversationSettings{
		Model: "gpt-5.5", ReasoningEffort: "high", ApprovalMode: domain.PermissionModeBypassPermissions,
	})
	if err != nil {
		t.Fatalf("SetTurnSettings: %v", err)
	}
	want := domain.ConversationSettings{Model: "gpt-5.5", ReasoningEffort: "high", ApprovalMode: domain.PermissionModeAuto}
	if got != want {
		t.Fatalf("settings = %+v, want %+v", got, want)
	}
	if asked := []ports.ChatTurnSettings{{Model: "gpt-5.5", Effort: "high", Approval: domain.PermissionModeBypassPermissions}}; !reflect.DeepEqual(gate.turns, asked) {
		t.Fatalf("gate saw %+v, want %+v", gate.turns, asked)
	}
	conversation, err := h.st.ConversationForSession(ctx, testSession)
	if err != nil {
		t.Fatalf("ConversationForSession: %v", err)
	}
	if conversation.Settings != want {
		t.Fatalf("stored settings = %+v, want %+v", conversation.Settings, want)
	}

	// A gate that cannot decide changes nothing.
	refusal := errors.New("LADO gate: database is locked")
	gate.clampErr = refusal
	if _, err := h.svc.SetTurnSettings(ctx, testSession, domain.ConversationSettings{Model: "gpt-5.4"}); !errors.Is(err, refusal) {
		t.Fatalf("SetTurnSettings error = %v, want the gate's", err)
	}
	if conversation, err := h.st.ConversationForSession(ctx, testSession); err != nil || conversation.Settings != want {
		t.Fatalf("stored settings after a gate error = %+v (%v), want %+v", conversation.Settings, err, want)
	}
}

// ladoModeConversation offers Claude Code's permission-mode option and records
// every option that reaches the provider.
type ladoModeConversation struct {
	*fakeConversation
	mu      sync.Mutex
	mode    string
	applied []string
}

func (c *ladoModeConversation) ListConfigOptions(context.Context) ([]ports.ChatConfigOption, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return []ports.ChatConfigOption{{
		ID: "mode", Type: ports.ChatConfigOptionSelect,
		Current: ports.ChatConfigOptionValue{Select: c.mode},
		Choices: []ports.ChatConfigOptionChoice{
			{Value: "default"}, {Value: "acceptEdits"}, {Value: "auto"}, {Value: "bypassPermissions"},
		},
	}}, nil
}

func (c *ladoModeConversation) SetConfigOption(ctx context.Context, id string, value ports.ChatConfigOptionValue) ([]ports.ChatConfigOption, error) {
	c.mu.Lock()
	c.applied = append(c.applied, id+":"+value.Select)
	if id == "mode" {
		c.mode = value.Select
	}
	c.mu.Unlock()
	return c.ListConfigOptions(ctx)
}

func (c *ladoModeConversation) appliedOptions() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.applied...)
}

func TestSetConfigOptionAsksTheLadoGate(t *testing.T) {
	st := openStore(t)
	ctx := context.Background()
	const worker = domain.SessionID("p1-2")
	if _, err := st.CreateSession(ctx, domain.SessionRecord{
		ID: worker, ProjectID: testProject, Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode,
		Mode: domain.SessionModeChat, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("seed worker: %v", err)
	}
	conv := &ladoModeConversation{fakeConversation: newFakeConversation(), mode: "acceptEdits"}
	svc := chatsvc.New(chatsvc.Options{
		Store: st, Sessions: st,
		Drivers: fakeRegistry{driver: fakeDriver{conv: conv}},
		Log:     slog.New(slog.DiscardHandler),
		NewID:   func() string { return "lado-config-option-id" },
	})
	t.Cleanup(func() { _ = svc.Stop(ctx, worker) })
	if _, err := svc.Start(ctx, chatsvc.StartConfig{
		SessionID: worker, ProjectID: testProject, Harness: domain.HarnessClaudeCode, WorkspacePath: t.TempDir(),
	}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	started := len(conv.appliedOptions())
	refusal := errors.New("refused by LADO")
	gate := &ladoRecordingGate{modeErr: refusal}
	svc.SetWorkGate(gate)

	if _, err := svc.SetConfigOption(ctx, worker, "mode", ports.ChatConfigOptionValue{Select: "bypassPermissions"}); !errors.Is(err, refusal) {
		t.Fatalf("SetConfigOption error = %v, want the gate's refusal", err)
	}
	if want := []domain.PermissionMode{domain.PermissionModeBypassPermissions}; !reflect.DeepEqual(gate.modes, want) {
		t.Fatalf("gate saw %v, want %v", gate.modes, want)
	}
	if applied := conv.appliedOptions()[started:]; len(applied) != 0 {
		t.Fatalf("provider received %v after a refusal, want nothing", applied)
	}

	// An option that selects no approval mode does not ask the gate, and a
	// mode the gate allows reaches the provider and is recorded.
	gate.modeErr = nil
	if _, err := svc.SetConfigOption(ctx, worker, "model", ports.ChatConfigOptionValue{Select: "opus"}); err != nil {
		t.Fatalf("SetConfigOption model: %v", err)
	}
	if _, err := svc.SetConfigOption(ctx, worker, "mode", ports.ChatConfigOptionValue{Select: "auto"}); err != nil {
		t.Fatalf("SetConfigOption mode: %v", err)
	}
	if want := []domain.PermissionMode{domain.PermissionModeBypassPermissions, domain.PermissionModeAuto}; !reflect.DeepEqual(gate.modes, want) {
		t.Fatalf("gate saw %v, want %v", gate.modes, want)
	}
	if applied, want := conv.appliedOptions()[started:], []string{"model:opus", "mode:auto"}; !reflect.DeepEqual(applied, want) {
		t.Fatalf("provider received %v, want %v", applied, want)
	}
	if conversation, err := st.ConversationForSession(ctx, worker); err != nil || conversation.Settings.ApprovalMode != domain.PermissionModeAuto {
		t.Fatalf("stored approval = %q (%v), want auto", conversation.Settings.ApprovalMode, err)
	}
}

// ladoReadOnlyGate marks one session read-only, as LADO's gate marks a plan
// worker.
type ladoReadOnlyGate struct {
	ladoRecordingGate
	readOnly domain.SessionID
}

func (g *ladoReadOnlyGate) ReadOnlySession(_ context.Context, id domain.SessionID) bool {
	return id == g.readOnly
}

// A session LADO keeps read-only, a plan worker, starts its provider in the
// read-only sandbox, as a reviewer does; another session does not.
func TestLadoReadOnlySessionStartsReadOnly(t *testing.T) {
	for _, readOnly := range []bool{true, false} {
		st := openStore(t)
		provider := newFakeConversation()
		var started ports.ChatStartConfig
		svc := chatsvc.New(chatsvc.Options{
			Store: st, Sessions: st,
			Drivers: fakeRegistry{driver: fakeDriver{conv: provider, startCfg: &started}},
			Log:     slog.New(slog.DiscardHandler),
			NewID:   func() string { return "plan-conversation" },
		})
		gate := &ladoReadOnlyGate{}
		if readOnly {
			gate.readOnly = testSession
		}
		svc.SetWorkGate(gate)
		if _, err := svc.Start(context.Background(), chatsvc.StartConfig{
			SessionID: testSession, ProjectID: testProject, Harness: domain.HarnessCodex, WorkspacePath: t.TempDir(),
		}); err != nil {
			t.Fatalf("Start: %v", err)
		}
		if started.ReadOnly != readOnly {
			t.Fatalf("read-only %v: provider started with ReadOnly %v", readOnly, started.ReadOnly)
		}
		svc.StopAll(context.Background())
	}
}

// ladoExecutionFixed is the refusal LADO's gate gives a LADO execution's
// agent or model change (service/ladogate AuthorizeExecutionChange).
func ladoExecutionFixed() error {
	return apierr.Conflict("LADO_EXECUTION_FIXED",
		"This session runs an approved LADO task: its agent and interface stay as approved.", nil)
}

// ladoExecutionFixedFor is the gate's refusal with the details it carries.
func ladoExecutionFixedFor(id domain.SessionID) error {
	return apierr.Conflict("LADO_EXECUTION_FIXED",
		"This session runs an approved LADO task: its agent and interface stay as approved.",
		map[string]any{"sessionId": string(id)})
}

// assertLadoModelRefusal checks that a refused model change names the model
// (#155): the gate's code and kind, change "model", and the gate's sessionId.
func assertLadoModelRefusal(t *testing.T, err error, id domain.SessionID) {
	t.Helper()
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || apiErr.Code != "LADO_EXECUTION_FIXED" {
		t.Fatalf("error = %v, want LADO_EXECUTION_FIXED", err)
	}
	if apiErr.Kind != apierr.KindConflict {
		t.Fatalf("kind = %v, want conflict", apiErr.Kind)
	}
	if got := apiErr.Details["change"]; got != "model" {
		t.Fatalf("details change = %v, want model (details %v)", got, apiErr.Details)
	}
	if got := apiErr.Details["sessionId"]; got != string(id) {
		t.Fatalf("details sessionId = %v, want %s", got, id)
	}
	if apiErr.Message == "" || apiErr.Message == ladoExecutionFixedFor(id).Error() {
		t.Fatalf("message = %q, want the model's message", apiErr.Message)
	}
}

// ladoApprovedModelHarness is a running session whose turns use approved,
// with high effort, as a LADO execution's controller holds the model it was
// spawned with.
func ladoApprovedModelHarness(t *testing.T, approved string) *harness {
	t.Helper()
	h := newHarness(t)
	if _, err := h.svc.SetTurnSettings(context.Background(), testSession, domain.ConversationSettings{
		Model: approved, ReasoningEffort: "high",
	}); err != nil {
		t.Fatalf("seed settings: %v", err)
	}
	return h
}

// A LADO execution's turn settings cannot move it to another model, an empty
// one (the provider's default) included: the gate refuses before anything is
// recorded.
func TestLadoModelGateRefusesAnExecutionsTurnModel(t *testing.T) {
	for _, requested := range []string{"gpt-5.4", ""} {
		h := ladoApprovedModelHarness(t, "gpt-5.5")
		ctx := context.Background()
		gate := &ladoRecordingGate{changeErr: ladoExecutionFixedFor(testSession)}
		h.svc.SetWorkGate(gate)
		before := h.ctrl.Settings()

		_, err := h.svc.SetTurnSettings(ctx, testSession, domain.ConversationSettings{
			Model: requested, ReasoningEffort: "low",
		})
		assertLadoModelRefusal(t, err, testSession)
		if want := []domain.SessionID{testSession}; !reflect.DeepEqual(gate.changes, want) {
			t.Fatalf("model %q: gate saw execution changes %v, want %v", requested, gate.changes, want)
		}
		if got := h.ctrl.Settings(); got != before {
			t.Fatalf("model %q: controller settings = %+v after a refusal, want %+v", requested, got, before)
		}
		if conversation, err := h.st.ConversationForSession(ctx, testSession); err != nil || conversation.Settings != before {
			t.Fatalf("model %q: stored settings = %+v (%v), want %+v", requested, conversation.Settings, err, before)
		}
	}
}

// The same model with another effort is no execution change: it is recorded,
// and the approval still stops at LADO's ceiling.
func TestLadoModelGateLetsAnExecutionChangeEffort(t *testing.T) {
	h := ladoApprovedModelHarness(t, "gpt-5.5")
	ctx := context.Background()
	gate := &ladoRecordingGate{changeErr: ladoExecutionFixed(), capTo: domain.PermissionModeAuto}
	h.svc.SetWorkGate(gate)

	got, err := h.svc.SetTurnSettings(ctx, testSession, domain.ConversationSettings{
		Model: "gpt-5.5", ReasoningEffort: "low", ApprovalMode: domain.PermissionModeBypassPermissions,
	})
	if err != nil {
		t.Fatalf("SetTurnSettings: %v", err)
	}
	want := domain.ConversationSettings{Model: "gpt-5.5", ReasoningEffort: "low", ApprovalMode: domain.PermissionModeAuto}
	if got != want || len(gate.changes) != 0 {
		t.Fatalf("settings = %+v after asking %v, want %+v without an execution question", got, gate.changes, want)
	}
	if conversation, err := h.st.ConversationForSession(ctx, testSession); err != nil || conversation.Settings != want {
		t.Fatalf("stored settings = %+v (%v), want %+v", conversation.Settings, err, want)
	}
}

// A session that is no LADO execution changes models as upstream: the gate is
// asked and lets it, and without a gate nothing is asked.
func TestLadoModelGateLeavesOtherSessionsTurnModels(t *testing.T) {
	for _, withGate := range []bool{true, false} {
		h := ladoApprovedModelHarness(t, "gpt-5.5")
		ctx := context.Background()
		gate := &ladoRecordingGate{}
		if withGate {
			h.svc.SetWorkGate(gate)
		}

		got, err := h.svc.SetTurnSettings(ctx, testSession, domain.ConversationSettings{Model: "gpt-5.4", ReasoningEffort: "high"})
		if err != nil || got.Model != "gpt-5.4" || h.ctrl.Settings().Model != "gpt-5.4" {
			t.Fatalf("gate %v: settings = %+v (%v), controller model %q; want gpt-5.4", withGate, got, err, h.ctrl.Settings().Model)
		}
		wantAsked := 0
		if withGate {
			wantAsked = 1
		}
		if len(gate.changes) != wantAsked {
			t.Fatalf("gate %v: execution questions %v, want %d", withGate, gate.changes, wantAsked)
		}
	}
}

// ladoModelConversation offers a model picker and an effort picker, as Claude
// Code's provider does, and records every option that reaches the provider.
type ladoModelConversation struct {
	*fakeConversation
	mu      sync.Mutex
	model   string
	effort  string
	applied []string
	// listErr, when set, fails every catalog read.
	listErr error
}

func (c *ladoModelConversation) ListConfigOptions(context.Context) ([]ports.ChatConfigOption, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.listErr != nil {
		return nil, c.listErr
	}
	return []ports.ChatConfigOption{
		{
			ID: "model", Category: "model", Type: ports.ChatConfigOptionSelect,
			Current: ports.ChatConfigOptionValue{Select: c.model},
			Choices: []ports.ChatConfigOptionChoice{{Value: "default"}, {Value: "opus"}, {Value: "sonnet"}},
		},
		{
			ID: "effort", Category: "thought_level", Type: ports.ChatConfigOptionSelect,
			Current: ports.ChatConfigOptionValue{Select: c.effort},
			Choices: []ports.ChatConfigOptionChoice{{Value: "low"}, {Value: "high"}},
		},
	}, nil
}

func (c *ladoModelConversation) SetConfigOption(ctx context.Context, id string, value ports.ChatConfigOptionValue) ([]ports.ChatConfigOption, error) {
	c.mu.Lock()
	c.applied = append(c.applied, id+":"+value.Select)
	switch id {
	case "model":
		c.model = value.Select
	case "effort":
		c.effort = value.Select
	}
	c.mu.Unlock()
	return c.ListConfigOptions(ctx)
}

func (c *ladoModelConversation) appliedOptions() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.applied...)
}

// startLadoModelWorker starts a Claude Code Chat worker whose picker shows
// "opus" while the controller's own model is still empty, as Claude's does.
func startLadoModelWorker(t *testing.T) (*chatsvc.Service, *ladoModelConversation, domain.SessionID) {
	t.Helper()
	st := openStore(t)
	ctx := context.Background()
	const worker = domain.SessionID("p1-2")
	if _, err := st.CreateSession(ctx, domain.SessionRecord{
		ID: worker, ProjectID: testProject, Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode,
		Mode: domain.SessionModeChat, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("seed worker: %v", err)
	}
	conv := &ladoModelConversation{fakeConversation: newFakeConversation(), model: "opus", effort: "high"}
	svc := chatsvc.New(chatsvc.Options{
		Store: st, Sessions: st,
		Drivers: fakeRegistry{driver: fakeDriver{conv: conv}},
		Log:     slog.New(slog.DiscardHandler),
		NewID:   func() string { return "lado-model-option-id" },
	})
	t.Cleanup(func() { _ = svc.Stop(ctx, worker) })
	if _, err := svc.Start(ctx, chatsvc.StartConfig{
		SessionID: worker, ProjectID: testProject, Harness: domain.HarnessClaudeCode, WorkspacePath: t.TempDir(),
	}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return svc, conv, worker
}

// A LADO execution's model picker cannot move it to another model: the gate
// refuses before the provider hears of it, and the controller keeps its
// settings.
func TestLadoModelGateRefusesAnExecutionsConfigModel(t *testing.T) {
	svc, conv, worker := startLadoModelWorker(t)
	ctx := context.Background()
	started := len(conv.appliedOptions())
	controller, err := svc.Controller(worker)
	if err != nil {
		t.Fatal(err)
	}
	before := controller.Settings()
	gate := &ladoRecordingGate{changeErr: ladoExecutionFixedFor(worker)}
	svc.SetWorkGate(gate)

	_, err = svc.SetConfigOption(ctx, worker, "model", ports.ChatConfigOptionValue{Select: "sonnet"})
	assertLadoModelRefusal(t, err, worker)
	if want := []domain.SessionID{worker}; !reflect.DeepEqual(gate.changes, want) {
		t.Fatalf("gate saw execution changes %v, want %v", gate.changes, want)
	}
	if applied := conv.appliedOptions()[started:]; len(applied) != 0 {
		t.Fatalf("provider received %v after a refusal, want nothing", applied)
	}
	if got := controller.Settings(); got != before {
		t.Fatalf("controller settings = %+v after a refusal, want %+v", got, before)
	}
}

// Picking the model the picker already shows, or another effort, is no
// execution change: the gate is not asked and the provider applies it.
func TestLadoModelGateLetsAnExecutionRepickItsModel(t *testing.T) {
	svc, conv, worker := startLadoModelWorker(t)
	ctx := context.Background()
	started := len(conv.appliedOptions())
	gate := &ladoRecordingGate{changeErr: ladoExecutionFixed()}
	svc.SetWorkGate(gate)

	if _, err := svc.SetConfigOption(ctx, worker, "model", ports.ChatConfigOptionValue{Select: "opus"}); err != nil {
		t.Fatalf("SetConfigOption model again: %v", err)
	}
	if _, err := svc.SetConfigOption(ctx, worker, "effort", ports.ChatConfigOptionValue{Select: "low"}); err != nil {
		t.Fatalf("SetConfigOption effort: %v", err)
	}
	if len(gate.changes) != 0 {
		t.Fatalf("gate saw execution changes %v, want none", gate.changes)
	}
	if applied, want := conv.appliedOptions()[started:], []string{"model:opus", "effort:low"}; !reflect.DeepEqual(applied, want) {
		t.Fatalf("provider received %v, want %v", applied, want)
	}
}

// A session that is no LADO execution picks models as upstream, with the
// gate installed or without it.
func TestLadoModelGateLetsOtherSessionsPickConfigModels(t *testing.T) {
	for _, withGate := range []bool{true, false} {
		svc, conv, worker := startLadoModelWorker(t)
		ctx := context.Background()
		started := len(conv.appliedOptions())
		gate := &ladoRecordingGate{}
		if withGate {
			svc.SetWorkGate(gate)
		}

		if _, err := svc.SetConfigOption(ctx, worker, "model", ports.ChatConfigOptionValue{Select: "sonnet"}); err != nil {
			t.Fatalf("gate %v: SetConfigOption: %v", withGate, err)
		}
		if applied, want := conv.appliedOptions()[started:], []string{"model:sonnet"}; !reflect.DeepEqual(applied, want) {
			t.Fatalf("gate %v: provider received %v, want %v", withGate, applied, want)
		}
		controller, err := svc.Controller(worker)
		if err != nil || controller.Settings().Model != "sonnet" {
			t.Fatalf("gate %v: controller model after the pick (%v), want sonnet", withGate, err)
		}
		wantAsked := 0
		if withGate {
			wantAsked = 1
		}
		if len(gate.changes) != wantAsked {
			t.Fatalf("gate %v: execution questions %v, want %d", withGate, gate.changes, wantAsked)
		}
	}
}

// When the catalog cannot be read, the gate's refusal of a "model" option
// still names the model (#155), as the other model refusals do.
func TestLadoModelGateNamesTheModelWhenTheCatalogFails(t *testing.T) {
	svc, conv, worker := startLadoModelWorker(t)
	ctx := context.Background()
	started := len(conv.appliedOptions())
	conv.mu.Lock()
	conv.listErr = errors.New("catalog unavailable")
	conv.mu.Unlock()
	gate := &ladoRecordingGate{changeErr: ladoExecutionFixedFor(worker)}
	svc.SetWorkGate(gate)

	_, err := svc.SetConfigOption(ctx, worker, "model", ports.ChatConfigOptionValue{Select: "sonnet"})
	assertLadoModelRefusal(t, err, worker)
	if want := []domain.SessionID{worker}; !reflect.DeepEqual(gate.changes, want) {
		t.Fatalf("gate saw execution changes %v, want %v", gate.changes, want)
	}
	if applied := conv.appliedOptions()[started:]; len(applied) != 0 {
		t.Fatalf("provider received %v after a refusal, want nothing", applied)
	}
}

// A gate error that is no LADO_EXECUTION_FIXED refusal, a read failure or
// another code, reaches the caller as the gate gave it (#155). A refusal
// without details still gains change "model".
func TestLadoModelGatePassesOtherGateErrors(t *testing.T) {
	others := []error{
		errors.New("LADO gate: database is locked"),
		apierr.Conflict("LADO_APPROVAL_ABOVE_CEILING", "above the ceiling", map[string]any{"sessionId": string(testSession)}),
	}
	for _, gateErr := range others {
		h := ladoApprovedModelHarness(t, "gpt-5.5")
		h.svc.SetWorkGate(&ladoRecordingGate{changeErr: gateErr})
		_, err := h.svc.SetTurnSettings(context.Background(), testSession, domain.ConversationSettings{Model: "gpt-5.4"})
		var apiErr *apierr.Error
		if !errors.Is(err, gateErr) || err.Error() != gateErr.Error() ||
			(errors.As(err, &apiErr) && apiErr.Details["change"] != nil) {
			t.Fatalf("SetTurnSettings error = %#v, want the gate's %#v as it is", err, gateErr)
		}
	}

	h := ladoApprovedModelHarness(t, "gpt-5.5")
	h.svc.SetWorkGate(&ladoRecordingGate{changeErr: ladoExecutionFixed()})
	_, err := h.svc.SetTurnSettings(context.Background(), testSession, domain.ConversationSettings{Model: "gpt-5.4"})
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || apiErr.Code != "LADO_EXECUTION_FIXED" || apiErr.Details["change"] != "model" {
		t.Fatalf("refusal without details = %#v, want LADO_EXECUTION_FIXED with change model", err)
	}
}

// ladoAnswerGate is ladoRecordingGate with the optional answer check (#143):
// it answers every answer with answerErr and records its targets.
type ladoAnswerGate struct {
	ladoRecordingGate
	answerErr error
	answers   []domain.SessionID
}

func (g *ladoAnswerGate) AuthorizeAnswer(_ context.Context, target domain.SessionID) error {
	g.answers = append(g.answers, target)
	return g.answerErr
}

// TestLadoGateRefusesAPersonsInputBeforeTheController covers the person's
// input that reaches a conversation without Send (#143): answers to its
// requests and edits of its prompts. The gate's refusal comes back before
// the controller sees anything.
func TestLadoGateRefusesAPersonsInputBeforeTheController(t *testing.T) {
	refusal := apierr.New(apierr.KindForbidden, domain.LadoHumanInputRequiresApp, "refused", nil)
	human := ports.ChatUserMessage{Text: "edited", Origin: domain.MessageOriginHuman}
	zero := int64(0)
	paths := []struct {
		name    string
		input   func(*harness) error
		origins []ports.SendOrigin
		answers int
	}{
		{"resolve", func(h *harness) error {
			return h.svc.Resolve(context.Background(), testSession, "r-1", ports.ChatDecision{ID: "accept"})
		}, nil, 1},
		{"resolve input", func(h *harness) error {
			return h.svc.ResolveInput(context.Background(), testSession, "r-1", ports.ChatInputResponse{Action: ports.ChatInputActionAccept})
		}, nil, 1},
		{"edit message", func(h *harness) error {
			_, err := h.svc.EditMessage(context.Background(), testSession, "turn-1", human)
			return err
		}, []ports.SendOrigin{ports.SendOriginHuman}, 0},
		{"edit queued turn", func(h *harness) error {
			return h.svc.EditQueuedTurn(context.Background(), testSession, "turn-1", chatsvc.QueuedMessageEdit{Text: "edited", ExpectedRevision: &zero})
		}, []ports.SendOrigin{ports.SendOriginHuman}, 0},
	}
	for _, path := range paths {
		t.Run(path.name, func(t *testing.T) {
			h := newHarness(t)
			gate := &ladoAnswerGate{ladoRecordingGate: ladoRecordingGate{err: refusal}, answerErr: refusal}
			h.svc.SetWorkGate(gate)
			if err := path.input(h); !errors.Is(err, refusal) {
				t.Fatalf("error = %v, want the gate's refusal", err)
			}
			if !reflect.DeepEqual(gate.origins, path.origins) || len(gate.answers) != path.answers {
				t.Fatalf("gate saw messages %v and %d answers, want %v and %d", gate.origins, len(gate.answers), path.origins, path.answers)
			}
			if _, ok := h.conv.decisionFor("r-1"); ok || h.conv.sendCallCount() != 0 {
				t.Fatal("the controller received the refused input")
			}
		})
	}
}

// TestLadoGateLetsAnAllowedAnswerThrough: with the gate allowing it, an
// answer reaches the provider as without a gate, and a gate without the
// optional answer check is not asked.
func TestLadoGateLetsAnAllowedAnswerThrough(t *testing.T) {
	for name, gate := range map[string]ports.WorkGate{
		"allowing gate":   &ladoAnswerGate{},
		"no answer check": &ladoRecordingGate{err: errors.New("messages only")},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.svc.SetWorkGate(gate)
			if err := h.svc.Resolve(context.Background(), testSession, "r-1", ports.ChatDecision{ID: "accept"}); err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			if _, ok := h.conv.decisionFor("r-1"); !ok {
				t.Fatal("the decision never reached the provider")
			}
		})
	}
}

// Switch-and-continue (#11994) asks the LADO gate before it stops the running
// turn: its continuation as a message, and a same-agent switch's model and
// approval as SetTurnSettings asks them. A refusal leaves the turn running.
func TestLadoGateRefusesSwitchAndContinueBeforeTheTurnStops(t *testing.T) {
	conv := newSwitchContinueFakeConversation()
	h := newHarnessWithConversation(t, conv)
	ctx := context.Background()
	if _, err := h.svc.SetTurnSettings(ctx, testSession, domain.ConversationSettings{Model: "sonnet", ApprovalMode: domain.PermissionModeAuto}); err != nil {
		t.Fatalf("SetTurnSettings: %v", err)
	}
	turn, err := h.svc.Send(ctx, testSession, ports.ChatUserMessage{Text: "work", ClientMessageID: "lado-switch-1", Origin: domain.MessageOriginHuman})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	conv.emit(ports.ChatEvent{Kind: ports.ChatEventTurnStarted, ProviderTurnID: turn.ProviderTurnID})

	humanRefused := apierr.New(apierr.KindForbidden, domain.LadoHumanInputRequiresApp, "from the app", nil)
	modeRefused := apierr.Conflict("LADO_APPROVAL_ABOVE_CEILING", "above the ceiling", nil)
	for name, tc := range map[string]struct {
		gate    *ladoRecordingGate
		req     chatsvc.SwitchAndContinueRequest
		code    string
		origins []ports.SendOrigin
	}{
		"person without the app": {
			gate: &ladoRecordingGate{err: humanRefused}, req: chatsvc.SwitchAndContinueRequest{Model: "opus"},
			code: domain.LadoHumanInputRequiresApp, origins: []ports.SendOrigin{ports.SendOriginHuman},
		},
		"another session": {
			gate: &ladoRecordingGate{err: apierr.Conflict("LADO_SEND_REFUSED", "refused", nil)}, req: chatsvc.SwitchAndContinueRequest{Model: "opus", SenderSessionID: "p1-9"},
			code: "LADO_SEND_REFUSED", origins: []ports.SendOrigin{ports.SendOriginSession},
		},
		"execution model": {
			gate: &ladoRecordingGate{changeErr: ladoExecutionFixedFor(testSession)}, req: chatsvc.SwitchAndContinueRequest{Model: "opus"},
			code: "LADO_EXECUTION_FIXED", origins: []ports.SendOrigin{ports.SendOriginHuman},
		},
		"execution model option": {
			gate: &ladoRecordingGate{changeErr: ladoExecutionFixedFor(testSession)}, req: chatsvc.SwitchAndContinueRequest{ConfigOptions: map[string]ports.ChatConfigOptionValue{"model": {Select: "opus"}}},
			code: "LADO_EXECUTION_FIXED", origins: []ports.SendOrigin{ports.SendOriginHuman},
		},
		"approval above the ceiling": {
			gate: &ladoRecordingGate{modeErr: modeRefused}, req: chatsvc.SwitchAndContinueRequest{PermissionMode: domain.PermissionModeBypassPermissions},
			code: "LADO_APPROVAL_ABOVE_CEILING", origins: []ports.SendOrigin{ports.SendOriginHuman},
		},
	} {
		h.svc.SetWorkGate(tc.gate)
		tc.req.ExpectedTurnID, tc.req.IdempotencyKey = turn.ID, "lado-"+name
		_, err := h.svc.SwitchAndContinue(ctx, testSession, tc.req)
		var apiErr *apierr.Error
		if !errors.As(err, &apiErr) || apiErr.Code != tc.code {
			t.Fatalf("%s: error = %v, want %s", name, err, tc.code)
		}
		if !reflect.DeepEqual(tc.gate.origins, tc.origins) {
			t.Fatalf("%s: gate saw origins %v, want %v", name, tc.gate.origins, tc.origins)
		}
		conv.cfgMu.Lock()
		interrupts := conv.interruptCalls
		conv.cfgMu.Unlock()
		if interrupts != 0 {
			t.Fatalf("%s: the running turn was interrupted %d times after a refusal", name, interrupts)
		}
		if got := h.ctrl.Settings(); got.Model != "sonnet" || got.ApprovalMode != domain.PermissionModeAuto {
			t.Fatalf("%s: settings = %+v after a refusal", name, got)
		}
	}
}

func TestLadoGateRefusesAGoalBeforeTheAgentWorksOnIt(t *testing.T) {
	conv := &goalConversation{fakeConversation: newFakeConversation()}
	h := newHarnessWithConversation(t, conv)
	gate := &ladoRecordingGate{err: apierr.New(apierr.KindForbidden, domain.LadoHumanInputRequiresApp, "from the app", nil)}
	h.svc.SetWorkGate(gate)
	ctx := caller.With(context.Background(), "p1-9")

	_, err := h.svc.StartGoal(ctx, testSession, "Ship", nil)
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || apiErr.Code != domain.LadoHumanInputRequiresApp {
		t.Fatalf("StartGoal error = %v, want %s", err, domain.LadoHumanInputRequiresApp)
	}
	if _, err := h.svc.SetGoalStatus(context.Background(), testSession, ports.ChatGoalActive); !errors.As(err, &apiErr) {
		t.Fatalf("resume error = %v, want a refusal", err)
	}
	if conv.objective != "" || len(conv.statuses) != 0 {
		t.Fatalf("the agent got objective %q statuses %v after a refusal", conv.objective, conv.statuses)
	}
	if want := []ports.SendOrigin{ports.SendOriginSession, ports.SendOriginHuman}; !reflect.DeepEqual(gate.origins, want) {
		t.Fatalf("gate saw origins %v, want %v", gate.origins, want)
	}
	if _, err := h.svc.SetGoalStatus(context.Background(), testSession, ports.ChatGoalPaused); err != nil {
		t.Fatalf("pausing is not input and must not ask the gate: %v", err)
	}
}
