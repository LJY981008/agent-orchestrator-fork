package chat_test

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/lifecycle"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	chatsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/chat"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/store"
)

// LADO #105: a chat host replays the approval or question it asked before a
// daemon restart. The replay must keep the projection running, keep the
// question answerable, and not report blocked for a request that settled.

// ladoInputAnswers records the structured answers a provider double received.
type ladoInputAnswers struct {
	mu      sync.Mutex
	answers map[string]ports.ChatInputResponse
}

func (a *ladoInputAnswers) ResolveInput(_ context.Context, requestID string, response ports.ChatInputResponse) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.answers == nil {
		a.answers = map[string]ports.ChatInputResponse{}
	}
	a.answers[requestID] = response
	return nil
}

func (a *ladoInputAnswers) answered(requestID string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	_, ok := a.answers[requestID]
	return ok
}

// ladoInputConversation is the plain fake that also answers questions.
type ladoInputConversation struct {
	*fakeConversation
	ladoInputAnswers
}

// ladoLiveInputConversation is a live-reconnected provider that answers
// questions, the shape a persistent ACP host has after a daemon restart.
type ladoLiveInputConversation struct {
	*liveReconnectedConversation
	ladoInputAnswers
}

func (c *ladoInputConversation) ResolveInput(ctx context.Context, requestID string, response ports.ChatInputResponse) error {
	return c.ladoInputAnswers.ResolveInput(ctx, requestID, response)
}

func (c *ladoLiveInputConversation) ResolveInput(ctx context.Context, requestID string, response ports.ChatInputResponse) error {
	return c.ladoInputAnswers.ResolveInput(ctx, requestID, response)
}

var (
	_ ports.ChatInputResponder = (*ladoInputConversation)(nil)
	_ ports.ChatInputResponder = (*ladoLiveInputConversation)(nil)
)

// ladoACPQuestion is an ACP question: a request id and no provider item.
func ladoACPQuestion(providerTurnID, requestID string) ports.ChatEvent {
	return ports.ChatEvent{
		Kind: ports.ChatEventInputRequested, ProviderTurnID: providerTurnID, RequestID: requestID,
		Input: &ports.ChatInputRequest{Mode: ports.ChatInputModeForm, Message: "Pick a value"},
	}
}

func ladoApproval(providerTurnID, requestID string) ports.ChatEvent {
	return ports.ChatEvent{
		Kind: ports.ChatEventApprovalRequested, ProviderTurnID: providerTurnID,
		ProviderItemID: requestID, RequestID: requestID, ActivityKind: domain.ActivityKindCommand,
		ActivityStatus: domain.ActivityStatusPending, Summary: "Run something",
	}
}

func ladoRequestRows(snapshot store.ConversationSnapshot, requestID string) []domain.ConversationActivity {
	var rows []domain.ConversationActivity
	for _, activity := range snapshot.Activities {
		if activity.RequestID == requestID {
			rows = append(rows, activity)
		}
	}
	return rows
}

func ladoHasMessage(snapshot store.ConversationSnapshot, text string) bool {
	for _, message := range snapshot.Messages {
		if message.Text == text {
			return true
		}
	}
	return false
}

// (a) The same ACP question projected twice keeps one pending row, the
// projection keeps going, and the question can still be answered.
func TestLadoInteractionReplaySameQuestionTwiceKeepsProjecting(t *testing.T) {
	provider := &ladoInputConversation{fakeConversation: newFakeConversation()}
	h := newHarnessWithConversation(t, provider)
	ctx := context.Background()
	turn, err := h.svc.Send(ctx, testSession, ports.ChatUserMessage{Text: "go", ClientMessageID: "c1"})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	const requestID = "acp-request:host:3"
	provider.emit(
		ports.ChatEvent{Kind: ports.ChatEventTurnStarted, ProviderTurnID: turn.ProviderTurnID},
		ladoACPQuestion(turn.ProviderTurnID, requestID),
		ladoACPQuestion(turn.ProviderTurnID, requestID),
		ports.ChatEvent{
			Kind: ports.ChatEventMessageCompleted, ProviderTurnID: turn.ProviderTurnID,
			ProviderItemID: "after-replay", Text: "still projecting",
		},
	)
	snapshot := h.awaitSnapshot(t, func(s store.ConversationSnapshot) bool {
		return ladoHasMessage(s, "still projecting")
	})
	rows := ladoRequestRows(snapshot, requestID)
	if len(rows) != 1 || rows[0].Status != domain.ActivityStatusPending {
		t.Fatalf("question rows = %+v, want one pending row", rows)
	}
	if got := h.ctrl.State(); got == ports.ChatControllerStopped {
		t.Fatalf("controller state = %q after the replay, want the projection still running", got)
	}

	if err := h.svc.ResolveInput(ctx, testSession, requestID, ports.ChatInputResponse{
		Action: ports.ChatInputActionAccept, Content: map[string]any{"value": "a"},
	}); err != nil {
		t.Fatalf("ResolveInput: %v", err)
	}
	if !provider.answered(requestID) {
		t.Fatal("the answer never reached the provider")
	}
	h.awaitSnapshot(t, func(s store.ConversationSnapshot) bool {
		rows := ladoRequestRows(s, requestID)
		return len(rows) == 1 && rows[0].Status == domain.ActivityStatusResolved
	})
	awaitActivitySignal(t, h, domain.ActivityActive, "chat.input.resolved")
}

// (b) A question pending when the daemon restarted, replayed by the
// live-reconnected host, stays one answerable row on the running turn.
func TestLadoInteractionReplayAfterLiveReconnectStaysAnswerable(t *testing.T) {
	st := openStore(t)
	reader := fullSnapshotReader(st)
	var ids atomic.Int32
	newID := func() string { return fmt.Sprintf("lado-replay-%d", ids.Add(1)) }
	firstProvider := &terminatingConversation{fakeConversation: newFakeConversation()}
	first := chatsvc.New(chatsvc.Options{
		Store: st, Reader: reader, Sessions: st,
		Drivers: fakeRegistry{driver: fakeDriver{conv: firstProvider}},
		Log:     slog.New(slog.DiscardHandler), NewID: newID,
	})
	firstController, err := first.Start(context.Background(), chatsvc.StartConfig{
		SessionID: testSession, ProjectID: testProject, Harness: domain.HarnessCodex,
		WorkspacePath: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("first Start: %v", err)
	}
	turn, err := firstController.Send(context.Background(), ports.ChatUserMessage{Text: "ask me"})
	if err != nil {
		t.Fatalf("first Send: %v", err)
	}
	const requestID = "acp-request:host:3"
	firstProvider.emit(
		ports.ChatEvent{
			Kind: ports.ChatEventTurnStarted, ProviderTurnID: turn.ProviderTurnID,
			ProviderConversationID: firstProvider.ProviderConversationID(),
		},
		ladoACPQuestion(turn.ProviderTurnID, requestID),
	)
	firstHarness := &harness{st: st, ctrl: firstController}
	firstHarness.awaitSnapshot(t, func(s store.ConversationSnapshot) bool {
		rows := ladoRequestRows(s, requestID)
		return len(rows) == 1 && rows[0].Status == domain.ActivityStatusPending
	})
	first.StopAll(context.Background())

	before, found, err := st.GetSession(context.Background(), testSession)
	if err != nil || !found {
		t.Fatalf("read before restart: found=%v err=%v", found, err)
	}
	before.Metadata.ProviderConversationID = firstProvider.ProviderConversationID()
	if err := st.UpdateSession(context.Background(), before); err != nil {
		t.Fatal(err)
	}
	lcm := lifecycle.New(st, nil)
	secondProvider := &ladoLiveInputConversation{liveReconnectedConversation: &liveReconnectedConversation{
		nativeHistoryConversation: &nativeHistoryConversation{fakeConversation: newFakeConversation()},
	}}
	// The wrapper must still look like a live, native-history provider.
	var asProvider ports.ChatConversation = secondProvider
	if live, ok := asProvider.(interface{ ReconnectedLive() bool }); !ok || !live.ReconnectedLive() {
		t.Fatal("wrapper hides ReconnectedLive")
	}
	if _, ok := asProvider.(interface {
		ReadHistory(context.Context) ([]ports.ChatEvent, error)
	}); !ok {
		t.Fatal("wrapper hides ReadHistory")
	}
	second := chatsvc.New(chatsvc.Options{
		Store: st, Reader: reader, Sessions: st,
		Drivers: fakeRegistry{driver: fakeDriver{conv: secondProvider}},
		Log:     slog.New(slog.DiscardHandler), NewID: newID,
	})
	t.Cleanup(func() { second.StopAll(context.Background()) })
	liveReconnect := false
	secondController, err := second.Start(context.Background(), chatsvc.StartConfig{
		SessionID: testSession, ProjectID: testProject, Harness: domain.HarnessCodex,
		WorkspacePath: t.TempDir(), ProviderConversationID: firstProvider.ProviderConversationID(),
		ControllerReady: func(result chatsvc.StartResult) (chatsvc.ControllerCommit, error) {
			liveReconnect = result.LiveReconnect
			return chatsvc.ControllerCommit{}, lcm.MarkChatReconnected(context.Background(), testSession, domain.SessionMetadata{
				ProviderConversationID: result.ProviderConversationID, ControllerGeneration: result.ControllerGeneration,
			})
		},
	})
	if err != nil {
		t.Fatalf("reconnect Start: %v", err)
	}
	if !liveReconnect {
		t.Fatal("same live provider was reported as a fresh spawn")
	}

	secondProvider.emit(
		ladoACPQuestion(turn.ProviderTurnID, requestID),
		ports.ChatEvent{
			Kind: ports.ChatEventMessageCompleted, ProviderTurnID: turn.ProviderTurnID,
			ProviderItemID: "after-reconnect-replay", Text: "projected after the replay",
		},
	)
	secondHarness := &harness{st: st, ctrl: secondController}
	snapshot := secondHarness.awaitSnapshot(t, func(s store.ConversationSnapshot) bool {
		return ladoHasMessage(s, "projected after the replay")
	})
	if got := secondController.State(); got == ports.ChatControllerStopped {
		t.Fatalf("controller state = %q after the replay, want the projection still running", got)
	}
	rows := ladoRequestRows(snapshot, requestID)
	if len(rows) != 1 || rows[0].Status != domain.ActivityStatusPending {
		t.Fatalf("question rows = %+v, want one pending row", rows)
	}
	// The dock shows a pending question with no turn or on a running turn.
	if rows[0].TurnID != "" {
		running := false
		for _, candidate := range snapshot.Turns {
			if candidate.ID == rows[0].TurnID {
				running = candidate.State == domain.TurnStateRunning
			}
		}
		if !running {
			t.Fatalf("question is linked to turn %q, which is not running: %+v", rows[0].TurnID, snapshot.Turns)
		}
	}

	if err := second.ResolveInput(context.Background(), testSession, requestID, ports.ChatInputResponse{
		Action: ports.ChatInputActionAccept, Content: map[string]any{"value": "a"},
	}); err != nil {
		t.Fatalf("ResolveInput after reconnect: %v", err)
	}
	if !secondProvider.answered(requestID) {
		t.Fatal("the answer never reached the reconnected provider")
	}
	secondHarness.awaitSnapshot(t, func(s store.ConversationSnapshot) bool {
		rows := ladoRequestRows(s, requestID)
		return len(rows) == 1 && rows[0].Status == domain.ActivityStatusResolved
	})
}

// (c) An approval resolved in this turn and then replayed stays resolved and
// reports no new blocked signal.
func TestLadoInteractionReplayOfResolvedApprovalReportsNothing(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	turn, err := h.svc.Send(ctx, testSession, ports.ChatUserMessage{Text: "go", ClientMessageID: "c1"})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	h.conv.emit(
		ports.ChatEvent{Kind: ports.ChatEventTurnStarted, ProviderTurnID: turn.ProviderTurnID},
		ladoApproval(turn.ProviderTurnID, "0"),
	)
	h.awaitSnapshot(t, func(s store.ConversationSnapshot) bool {
		rows := ladoRequestRows(s, "0")
		return len(rows) == 1 && rows[0].Status == domain.ActivityStatusPending
	})
	awaitActivitySignal(t, h, domain.ActivityBlocked, "chat.approval.requested")
	if err := h.svc.Resolve(ctx, testSession, "0", ports.ChatDecision{ID: "accept"}); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	awaitActivitySignal(t, h, domain.ActivityActive, "chat.approval.resolved")
	blockedBefore := countActivitySignals(h.activity.snapshot(), domain.ActivityBlocked, "chat.approval.requested")

	h.conv.emit(
		ladoApproval(turn.ProviderTurnID, "0"),
		ports.ChatEvent{
			Kind: ports.ChatEventMessageCompleted, ProviderTurnID: turn.ProviderTurnID,
			ProviderItemID: "after-approval-replay", Text: "after the approval replay",
		},
	)
	snapshot := h.awaitSnapshot(t, func(s store.ConversationSnapshot) bool {
		return ladoHasMessage(s, "after the approval replay")
	})
	rows := ladoRequestRows(snapshot, "0")
	if len(rows) != 1 || rows[0].Status != domain.ActivityStatusResolved {
		t.Fatalf("approval rows = %+v, want the one resolved row kept", rows)
	}
	if got := countActivitySignals(h.activity.snapshot(), domain.ActivityBlocked, "chat.approval.requested"); got != blockedBefore {
		t.Fatalf("blocked approval signals = %d, want %d: a settled replay must not report blocked", got, blockedBefore)
	}
}

// (d) A provider that reuses an id in a new turn sends a new request; it
// reports blocked again so a person still sees that the session waits.
func TestLadoInteractionReplayReusedIDInNewTurnReportsBlocked(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	first, err := h.svc.Send(ctx, testSession, ports.ChatUserMessage{Text: "first", ClientMessageID: "c1"})
	if err != nil {
		t.Fatalf("first Send: %v", err)
	}
	h.conv.emit(
		ports.ChatEvent{Kind: ports.ChatEventTurnStarted, ProviderTurnID: first.ProviderTurnID},
		ladoApproval(first.ProviderTurnID, "0"),
	)
	awaitActivitySignal(t, h, domain.ActivityBlocked, "chat.approval.requested")
	if err := h.svc.Resolve(ctx, testSession, "0", ports.ChatDecision{ID: "accept"}); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	h.conv.emit(ports.ChatEvent{Kind: ports.ChatEventTurnCompleted, ProviderTurnID: first.ProviderTurnID})
	h.awaitSnapshot(t, func(s store.ConversationSnapshot) bool {
		for _, candidate := range s.Turns {
			if candidate.ID == first.ID {
				return candidate.State.Terminal()
			}
		}
		return false
	})

	second, err := h.svc.Send(ctx, testSession, ports.ChatUserMessage{Text: "second", ClientMessageID: "c2"})
	if err != nil {
		t.Fatalf("second Send: %v", err)
	}
	if second.ProviderTurnID == first.ProviderTurnID {
		t.Fatalf("second turn reused provider turn id %q", second.ProviderTurnID)
	}
	blockedBefore := countActivitySignals(h.activity.snapshot(), domain.ActivityBlocked, "chat.approval.requested")
	h.conv.emit(
		ports.ChatEvent{Kind: ports.ChatEventTurnStarted, ProviderTurnID: second.ProviderTurnID},
		ladoApproval(second.ProviderTurnID, "0"),
	)
	h.awaitSnapshot(t, func(s store.ConversationSnapshot) bool {
		rows := ladoRequestRows(s, "0")
		return len(rows) == 1 && rows[0].Status == domain.ActivityStatusPending
	})
	deadline := time.Now().Add(5 * time.Second)
	for countActivitySignals(h.activity.snapshot(), domain.ActivityBlocked, "chat.approval.requested") <= blockedBefore {
		if time.Now().After(deadline) {
			t.Fatalf("activity signals = %v, want a new blocked approval signal for the new turn", h.activity.snapshot())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// ladoAnsweredFirstStore reads no pending interaction, as if a person answered
// the request between its projection and any later read.
type ladoAnsweredFirstStore struct{ chatsvc.Store }

func (ladoAnsweredFirstStore) HasPendingConversationInteractions(context.Context, string) (bool, error) {
	return false, nil
}

// (e) Whether a request is a settled replay is decided as it is projected,
// not by a later read of pending rows: a request answered at once (CI caught
// this as a race with Resolve) still reports blocked.
func TestLadoInteractionReplayNewRequestReportsBlockedEvenIfAnsweredAtOnce(t *testing.T) {
	h := newHarnessWithConversationAndStore(t, nil, func(st *sqlite.Store) chatsvc.Store {
		return ladoAnsweredFirstStore{Store: st}
	})
	ctx := context.Background()
	turn, err := h.svc.Send(ctx, testSession, ports.ChatUserMessage{Text: "go", ClientMessageID: "c1"})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	h.conv.emit(
		ports.ChatEvent{Kind: ports.ChatEventTurnStarted, ProviderTurnID: turn.ProviderTurnID},
		ladoApproval(turn.ProviderTurnID, "0"),
		ladoACPQuestion(turn.ProviderTurnID, "acp-request:host:4"),
	)
	awaitActivitySignal(t, h, domain.ActivityBlocked, "chat.approval.requested")
	awaitActivitySignal(t, h, domain.ActivityBlocked, "chat.input.requested")
}
