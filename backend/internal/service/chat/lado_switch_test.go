package chat_test

// LADO fork: the worker gate and LADO's launch values on upstream's Chat
// provider switch (provider_switch.go), which replaced the session manager's
// agent switch LADO hooked before.

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	chatsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/chat"
)

// A LADO execution keeps its approved agent: the switch is refused before the
// source stops.
func TestLadoGateRefusesAChatProviderSwitchToAnotherAgent(t *testing.T) {
	h, _, _ := newEditHarness(t, false)
	ctx := context.Background()
	refusal := errors.New("refused by LADO")
	gate := &ladoRecordingGate{changeErr: refusal}
	h.svc.SetWorkGate(gate)
	source, err := h.svc.Controller(testSession)
	if err != nil {
		t.Fatal(err)
	}
	before, _, _ := h.st.GetSession(ctx, testSession)

	err = h.svc.SwitchProvider(ctx, testSession, domain.ProviderSwitchRequest{TargetHarness: domain.HarnessClaudeCode, IdempotencyKey: "lado"})
	if !errors.Is(err, refusal) || !reflect.DeepEqual(gate.changes, []domain.SessionID{testSession}) {
		t.Fatalf("switch = %v after asking %v, want the gate's refusal", err, gate.changes)
	}
	after, _, _ := h.st.GetSession(ctx, testSession)
	current, err := h.svc.Controller(testSession)
	if after.Harness != before.Harness || err != nil || current != source || !h.svc.HasLiveChatController(testSession) {
		t.Fatalf("after a refusal: harness %q, controller replaced %v (%v); want the source running", after.Harness, current != source, err)
	}
}

// On the agent already running, another model is an execution change and a
// new approval mode stays at the ceiling; another effort is neither.
func TestLadoGateOnTheActiveAgentsPicks(t *testing.T) {
	h, _, _ := newEditHarness(t, false)
	ctx := context.Background()
	refusal := errors.New("refused by LADO")
	gate := &ladoRecordingGate{changeErr: refusal, capTo: domain.PermissionModeAuto}
	h.svc.SetWorkGate(gate)
	source, err := h.svc.Controller(testSession)
	if err != nil {
		t.Fatal(err)
	}
	record, _, _ := h.st.GetSession(ctx, testSession)
	model := source.Settings().Model

	_, err = h.svc.SwitchProviderReport(ctx, testSession, domain.ProviderSwitchRequest{TargetHarness: record.Harness, Model: "picked-model"})
	if !errors.Is(err, refusal) || source.Settings().Model != model {
		t.Fatalf("model pick = %v, model %q; want the refusal and %q kept", err, source.Settings().Model, model)
	}

	gate.changes = nil
	result, err := h.svc.SwitchProviderReport(ctx, testSession, domain.ProviderSwitchRequest{
		TargetHarness: record.Harness, Effort: "high", PermissionMode: domain.PermissionModeBypassPermissions,
	})
	if err != nil || !result.SettingsUpdated || len(gate.changes) != 0 {
		t.Fatalf("effort and approval pick = %+v, %v after asking %v; want it applied without an execution question", result, err, gate.changes)
	}
	if got := source.Settings(); got.ReasoningEffort != "high" || got.ApprovalMode != domain.PermissionModeAuto {
		t.Fatalf("settings = %+v, want high effort at the LADO ceiling (auto)", got)
	}
}

// ladoSwitchTargeter stands in for the session manager: it switches no
// terminal and rebuilds LADO's parts of a Chat switch target's launch.
type ladoSwitchTargeter struct {
	mu    sync.Mutex
	err   error
	asked []domain.AgentHarness
}

func (t *ladoSwitchTargeter) SwitchTUIProvider(context.Context, domain.SessionID, domain.ProviderSwitchRequest) error {
	return errors.New("no terminal sessions here")
}

func (t *ladoSwitchTargeter) LadoChatSwitchTarget(_ context.Context, _ domain.SessionID, cfg chatsvc.StartConfig) (chatsvc.StartConfig, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.asked = append(t.asked, cfg.Harness)
	if t.err != nil {
		return cfg, t.err
	}
	cfg.SystemPrompt = "LADO section for " + string(cfg.Harness)
	return cfg, nil
}

// A live Chat switch starts its target on a copy of the source's launch;
// LADO's parts of it are rebuilt for the target, before the source stops.
func TestLiveChatSwitchTargetGetsLadoValuesForItsAgent(t *testing.T) {
	h, _, driver := newEditHarness(t, false)
	ctx := context.Background()
	targeter := &ladoSwitchTargeter{err: errors.New("LADO setup unavailable")}
	h.svc.SetTerminalProviderSwitcher(targeter)
	source, err := h.svc.Controller(testSession)
	if err != nil {
		t.Fatal(err)
	}

	var refusal *domain.ProviderSwitchError
	err = h.svc.SwitchProvider(ctx, testSession, domain.ProviderSwitchRequest{TargetHarness: domain.HarnessClaudeCode, IdempotencyKey: "fails"})
	if !errors.As(err, &refusal) || refusal.Kind != domain.ProviderSwitchRefusalUnavailable {
		t.Fatalf("switch with a failing LADO hook = %v, want an unavailable refusal", err)
	}
	if current, err := h.svc.Controller(testSession); err != nil || current != source {
		t.Fatalf("the source stopped for a refusal: %v", err)
	}

	targeter.err = nil
	var started ports.ChatStartConfig
	driver.beforeStart = func(cfg ports.ChatStartConfig) { started = cfg }
	if err := h.svc.SwitchProvider(ctx, testSession, domain.ProviderSwitchRequest{TargetHarness: domain.HarnessClaudeCode, IdempotencyKey: "lado"}); err != nil {
		t.Fatalf("SwitchProvider: %v", err)
	}
	if started.SystemPrompt != "LADO section for "+string(domain.HarnessClaudeCode) {
		t.Fatalf("target started with prompt %q, want LADO's for Claude Code", started.SystemPrompt)
	}
	if want := []domain.AgentHarness{domain.HarnessClaudeCode, domain.HarnessClaudeCode}; !reflect.DeepEqual(targeter.asked, want) {
		t.Fatalf("asked for %v, want %v", targeter.asked, want)
	}
}
