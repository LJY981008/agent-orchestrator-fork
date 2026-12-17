package chat_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/projectmemo"
	chatsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/chat"
	sqlite "github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/store"
)

// LADO fork (#186): the orchestrator auto clear.

const (
	autoClearLargeContext = 120000 // above the 80000 default
	autoClearSmallContext = 50000
	autoClearIdle         = 61 * time.Minute // past the 60 minute default
)

// autoClearSettingsReader stands in for the store's project settings.
type autoClearSettingsReader struct {
	mu       sync.Mutex
	settings domain.LadoProjectSettings
}

func newAutoClearSettings() *autoClearSettingsReader {
	return &autoClearSettingsReader{settings: domain.LadoProjectSettings{
		ProjectID: testProject, LadoMode: true, OrchestratorAutoClear: domain.DefaultLadoOrchestratorAutoClear(),
	}}
}

func (r *autoClearSettingsReader) LadoProjectSettings(context.Context, domain.ProjectID) (domain.LadoProjectSettings, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.settings, nil
}

func (r *autoClearSettingsReader) update(change func(*domain.LadoProjectSettings)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	change(&r.settings)
}

// withUsage reports contextUsed before every answer that is not a memo
// request, the way a provider reports usage after a turn's model call.
func withUsage(contextUsed int64, inner memoResponder) memoResponder {
	return func(conv *fakeConversation, msg ports.ChatUserMessage, providerTurnID string) {
		if !isMemoRequest(msg) {
			conv.emit(ports.ChatEvent{Kind: ports.ChatEventUsage, Usage: &ports.ChatUsage{
				ContextUsed: contextUsed, ContextWindow: 200000, ContextKnown: true,
			}})
		}
		inner(conv, msg, providerTurnID)
	}
}

// blockingMemo answers memo requests only once release closes.
func blockingMemo(release <-chan struct{}, memo string) memoResponder {
	return func(conv *fakeConversation, msg ports.ChatUserMessage, providerTurnID string) {
		if !isMemoRequest(msg) {
			answerTurn(conv, providerTurnID, "reply to "+msg.Text, domain.TurnStateCompleted)
			return
		}
		go func() {
			<-release
			answerTurn(conv, providerTurnID, memo, domain.TurnStateCompleted)
		}()
	}
}

type autoClearHarness struct {
	*memoHarness
	settings *autoClearSettingsReader
}

type autoClearOptions struct {
	memo memoHarnessOptions
	// harness is the session row's harness; claude-code when empty.
	harness domain.AgentHarness
	// noSettings leaves the service without a settings reader.
	noSettings bool
}

// newAutoClearHarness starts an orchestrator over the memo harness and marks
// its session row a Claude session, which is what the auto clear reads.
func newAutoClearHarness(t *testing.T, opts autoClearOptions) *autoClearHarness {
	t.Helper()
	h := &autoClearHarness{memoHarness: newMemoHarness(t, opts.memo), settings: newAutoClearSettings()}
	ctx := context.Background()
	record, found, err := h.st.GetSession(ctx, testSession)
	if err != nil || !found {
		t.Fatalf("GetSession: found=%v err=%v", found, err)
	}
	record.Harness = domain.HarnessClaudeCode
	if opts.harness != "" {
		record.Harness = opts.harness
	}
	if err := h.st.UpdateSession(ctx, record); err != nil {
		t.Fatalf("UpdateSession: %v", err)
	}
	if !opts.noSettings {
		h.svc.SetOrchestratorAutoClearSettings(h.settings)
	}
	return h
}

// warm runs one completed turn that reports usage and waits for the usage to
// be stored.
func (h *autoClearHarness) warm(t *testing.T, contextUsed int64) {
	t.Helper()
	turn := h.send(t, "warm", domain.MessageOriginHuman)
	h.awaitTurnState(t, turn.ID, domain.TurnStateCompleted)
	h.awaitSnapshot(t, func(s sqlite.ConversationSnapshot) bool {
		return s.Conversation.Usage != nil && s.Conversation.Usage.ContextUsed == contextUsed
	})
}

func (h *autoClearHarness) sendClient(t *testing.T, svc *chatsvc.Service, text, clientID string, origin domain.MessageOrigin) domain.ConversationTurn {
	t.Helper()
	turn, err := svc.Send(context.Background(), testSession, ports.ChatUserMessage{
		Text: text, ClientMessageID: clientID, Origin: origin,
	})
	if err != nil {
		t.Fatalf("Send %q: %v", text, err)
	}
	return turn
}

func (h *autoClearHarness) activeBranch(t *testing.T) string {
	t.Helper()
	conversation, err := h.st.ConversationForSession(context.Background(), testSession)
	if err != nil {
		t.Fatalf("ConversationForSession: %v", err)
	}
	return conversation.ActiveBranchID
}

func memoRequests(conv *fakeConversation) int {
	count := 0
	for _, msg := range conv.sentMessages() {
		if isMemoRequest(msg) {
			count++
		}
	}
	return count
}

func autoClearSkippedRows(t *testing.T, activities []domain.ConversationActivity) []map[string]string {
	t.Helper()
	var rows []map[string]string
	for _, activity := range activities {
		if activity.Kind != domain.ActivityKindSystem || len(activity.Detail) == 0 {
			continue
		}
		var detail map[string]string
		if json.Unmarshal(activity.Detail, &detail) == nil && detail["event"] == chatsvc.AutoClearSkippedEvent {
			if activity.Status != domain.ActivityStatusFailed {
				t.Fatalf("auto clear skipped row status = %q", activity.Status)
			}
			rows = append(rows, detail)
		}
	}
	return rows
}

func boundaryDetail(t *testing.T, activity domain.ConversationActivity) map[string]string {
	t.Helper()
	var detail map[string]string
	if err := json.Unmarshal(activity.Detail, &detail); err != nil {
		t.Fatalf("boundary detail: %v", err)
	}
	return detail
}

func countText(texts []string, text string) int {
	count := 0
	for _, got := range texts {
		if got == text {
			count++
		}
	}
	return count
}

// requireSentOnSource waits for text to reach the source provider as a usual
// send and checks nothing cleared the conversation.
func (h *autoClearHarness) requireSentOnSource(t *testing.T, turn domain.ConversationTurn, text string, wantSent int) {
	t.Helper()
	h.awaitTurnState(t, turn.ID, domain.TurnStateCompleted)
	sent := awaitSentCount(t, h.conv, wantSent)
	if got := countText(h.conv.sentTexts(), text); got != 1 || sent[wantSent-1].Text != text {
		t.Fatalf("source provider got %v; want %q once, last", h.conv.sentTexts(), text)
	}
	if n := memoRequests(h.conv); n != 0 {
		t.Fatalf("memo requests = %d, want none", n)
	}
	snapshot := h.awaitSnapshot(t, func(sqlite.ConversationSnapshot) bool { return true })
	if boundaries := clearBoundaries(t, snapshot.Activities); len(boundaries) != 0 {
		t.Fatalf("clear boundaries = %d, want none", len(boundaries))
	}
	if h.drv.latest("thread-fresh-2") != nil {
		t.Fatal("a fresh provider conversation was started")
	}
}

func TestAutoClearClearsIdleLargeOrchestratorBeforeTheMessage(t *testing.T) {
	h := newAutoClearHarness(t, autoClearOptions{memo: memoHarnessOptions{
		respond: withUsage(autoClearLargeContext, replyWithMemo("<ao-project-memo>\nScope: issue 186.\n</ao-project-memo>")),
	}})
	h.warm(t, autoClearLargeContext)
	before := h.activeBranch(t)
	h.advance(autoClearIdle)

	turn := h.sendClient(t, h.svc, "hello again", "client-hello", domain.MessageOriginHuman)
	if turn.ID == "" || turn.State != domain.TurnStateQueued {
		t.Fatalf("send = %+v, want a queued turn while the clear runs", turn)
	}

	// The message is the new conversation's first turn and reads the memo.
	fresh := awaitFreshConversation(t, h.drv)
	sent := awaitSentCount(t, fresh, 1)
	if sent[0].Text != "hello again" {
		t.Fatalf("fresh provider got %v", fresh.sentTexts())
	}
	requireMemoResource(t, sent[0], "Scope: issue 186.")

	// The source answered the memo request and never got the message.
	if got := h.conv.sentTexts(); len(got) != 2 || got[0] != "warm" || !isMemoRequest(h.conv.sentMessages()[1]) {
		t.Fatalf("source provider got %v", got)
	}
	saved, err := h.memos.Get(testProject)
	if err != nil || saved.Body != "Scope: issue 186." || saved.Source != projectmemo.SourceClear {
		t.Fatalf("saved memo = %+v, %v", saved, err)
	}

	snapshot := h.awaitSnapshot(t, func(s sqlite.ConversationSnapshot) bool {
		return len(clearBoundaries(t, s.Activities)) == 1 && s.Conversation.ActiveBranchID != before
	})
	boundary := clearBoundaries(t, snapshot.Activities)[0]
	if detail := boundaryDetail(t, boundary); detail["trigger"] != "auto" {
		t.Fatalf("boundary detail = %+v, want trigger auto", detail)
	}
	after := snapshot.Conversation.ActiveBranchID
	var carried *domain.ConversationMessage
	for i, message := range snapshot.Messages {
		if message.Text == "hello again" && message.ClientMessageID == "client-hello:after-clear" {
			carried = &snapshot.Messages[i]
		}
	}
	if carried == nil || carried.Sequence <= boundary.Sequence {
		t.Fatalf("carried message = %+v, want after the divider at %d", carried, boundary.Sequence)
	}
	carriedTurn, err := h.st.TurnByID(context.Background(), carried.TurnID)
	if err != nil || carriedTurn.BranchID != after {
		t.Fatalf("carried turn = %+v, %v; want on branch %s", carriedTurn, err, after)
	}
	original, err := h.st.TurnByID(context.Background(), turn.ID)
	if err != nil || original.State != domain.TurnStateCancelled {
		t.Fatalf("original turn = %+v, %v; want moved (cancelled)", original, err)
	}
}

func TestAutoClearSkipsWhenOnlyIdle(t *testing.T) {
	h := newAutoClearHarness(t, autoClearOptions{memo: memoHarnessOptions{
		respond: withUsage(autoClearSmallContext, replyWithMemo("<ao-project-memo>m</ao-project-memo>")),
	}})
	h.warm(t, autoClearSmallContext)
	h.advance(autoClearIdle)
	turn := h.send(t, "small", domain.MessageOriginHuman)
	h.requireSentOnSource(t, turn, "small", 2)
}

func TestAutoClearSkipsWhenOnlyLarge(t *testing.T) {
	h := newAutoClearHarness(t, autoClearOptions{memo: memoHarnessOptions{
		respond: withUsage(autoClearLargeContext, replyWithMemo("<ao-project-memo>m</ao-project-memo>")),
	}})
	h.warm(t, autoClearLargeContext)
	h.advance(30 * time.Minute)
	turn := h.send(t, "recent", domain.MessageOriginHuman)
	h.requireSentOnSource(t, turn, "recent", 2)
}

func TestAutoClearMemoFailureSendsTheMessageOnTheSource(t *testing.T) {
	cases := []struct {
		name    string
		respond memoResponder
		code    string
	}{
		{name: "memo missing", respond: replyWithMemo("I would rather not."), code: chatsvc.ClearMemoCodeMissing},
		{
			name: "memo turn failed",
			respond: func(conv *fakeConversation, msg ports.ChatUserMessage, providerTurnID string) {
				state := domain.TurnStateCompleted
				if isMemoRequest(msg) {
					state = domain.TurnStateFailed
				}
				answerTurn(conv, providerTurnID, "reply to "+msg.Text, state)
			},
			code: chatsvc.ClearMemoCodeTurnFailed,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newAutoClearHarness(t, autoClearOptions{memo: memoHarnessOptions{
				respond: withUsage(autoClearLargeContext, tc.respond), budget: 2 * time.Second, interruptWait: time.Second,
			}})
			h.warm(t, autoClearLargeContext)
			before := h.activeBranch(t)
			h.advance(autoClearIdle)

			turn := h.send(t, "next", domain.MessageOriginHuman)
			h.awaitTurnState(t, turn.ID, domain.TurnStateCompleted)
			sent := awaitSentCount(t, h.conv, 3)
			if !isMemoRequest(sent[1]) || sent[2].Text != "next" || countText(h.conv.sentTexts(), "next") != 1 {
				t.Fatalf("source provider got %v; want warm, the memo request, then next once", h.conv.sentTexts())
			}
			snapshot := h.awaitSnapshot(t, func(s sqlite.ConversationSnapshot) bool {
				return len(autoClearSkippedRows(t, s.Activities)) == 1
			})
			if row := autoClearSkippedRows(t, snapshot.Activities)[0]; row["code"] != tc.code {
				t.Fatalf("skipped row = %+v, want code %s", row, tc.code)
			}
			if rows := memoFailureRows(t, snapshot.Activities); len(rows) != 0 {
				t.Fatalf("project_memo.failed rows = %v, want none", rows)
			}
			if n := len(clearBoundaries(t, snapshot.Activities)); n != 0 {
				t.Fatalf("clear boundaries = %d, want none", n)
			}
			if after := h.activeBranch(t); after != before {
				t.Fatalf("active branch moved from %s to %s", before, after)
			}
			if h.drv.latest("thread-fresh-2") != nil {
				t.Fatal("a fresh provider conversation was started")
			}
		})
	}
}

func TestAutoClearMemoTimeoutSendsTheMessageOnce(t *testing.T) {
	silent := func(conv *fakeConversation, msg ports.ChatUserMessage, providerTurnID string) {
		if !isMemoRequest(msg) {
			answerTurn(conv, providerTurnID, "reply to "+msg.Text, domain.TurnStateCompleted)
			return
		}
		conv.emit(ports.ChatEvent{Kind: ports.ChatEventTurnStarted, ProviderTurnID: providerTurnID})
	}
	h := newAutoClearHarness(t, autoClearOptions{memo: memoHarnessOptions{
		respond: withUsage(autoClearLargeContext, silent), budget: 300 * time.Millisecond,
		interruptWait: time.Second, interruptStops: true,
	}})
	h.warm(t, autoClearLargeContext)
	h.advance(autoClearIdle)

	turn := h.send(t, "next", domain.MessageOriginHuman)
	h.awaitTurnState(t, turn.ID, domain.TurnStateCompleted)
	if got := h.conv.sentTexts(); len(got) != 3 || countText(got, "next") != 1 || got[2] != "next" {
		t.Fatalf("source provider got %v; want next once after the memo request", got)
	}
	snapshot := h.awaitSnapshot(t, func(s sqlite.ConversationSnapshot) bool {
		return len(autoClearSkippedRows(t, s.Activities)) == 1
	})
	if row := autoClearSkippedRows(t, snapshot.Activities)[0]; row["code"] != chatsvc.ClearMemoCodeTimeout {
		t.Fatalf("skipped row = %+v", row)
	}
	if n := len(clearBoundaries(t, snapshot.Activities)); n != 0 {
		t.Fatalf("clear boundaries = %d, want none", n)
	}
}

func TestAutoClearRetrySameClientIDDoesNotClearTwice(t *testing.T) {
	t.Run("during and after the clear", testAutoClearRetryDuringTheClear)
	t.Run("long after a usual send", func(t *testing.T) {
		// The response to a recorded message was lost, and the browser
		// retries it after the conversation went idle. The retry is the
		// recorded message, not a new one to clear for.
		h := newAutoClearHarness(t, autoClearOptions{memo: memoHarnessOptions{
			respond: withUsage(autoClearLargeContext, replyWithMemo("<ao-project-memo>m</ao-project-memo>")),
		}})
		h.warm(t, autoClearLargeContext)
		first := h.sendClient(t, h.svc, "hello", "client-lost", domain.MessageOriginHuman)
		h.awaitTurnState(t, first.ID, domain.TurnStateCompleted)
		h.advance(autoClearIdle)
		h.sendClient(t, h.svc, "hello", "client-lost", domain.MessageOriginHuman)
		// A daemon notice never clears; it reaches the source only when the
		// retry did not start a clear and hold the conversation.
		h.send(t, "later", domain.MessageOriginDaemon)
		awaitSentCount(t, h.conv, 3)
		if got := h.conv.sentTexts(); len(got) != 3 || countText(got, "hello") != 1 || got[2] != "later" {
			t.Fatalf("source provider got %v", got)
		}
		if n := memoRequests(h.conv); n != 0 {
			t.Fatalf("memo requests = %d, want none", n)
		}
		snapshot := h.awaitSnapshot(t, func(sqlite.ConversationSnapshot) bool { return true })
		if n := len(clearBoundaries(t, snapshot.Activities)); n != 0 {
			t.Fatalf("clear boundaries = %d, want none", n)
		}
	})
}

func testAutoClearRetryDuringTheClear(t *testing.T) {
	release := make(chan struct{})
	h := newAutoClearHarness(t, autoClearOptions{memo: memoHarnessOptions{
		respond: withUsage(autoClearLargeContext, blockingMemo(release, "<ao-project-memo>retry memo</ao-project-memo>")),
	}})
	h.warm(t, autoClearLargeContext)
	h.advance(autoClearIdle)

	h.sendClient(t, h.svc, "hello", "client-retry", domain.MessageOriginHuman)
	awaitSentCount(t, h.conv, 2) // warm, then the memo request
	// The browser retries while the memo turn runs.
	h.sendClient(t, h.svc, "hello", "client-retry", domain.MessageOriginHuman)
	close(release)

	fresh := awaitFreshConversation(t, h.drv)
	awaitSentCount(t, fresh, 1)
	// And once more after the clear.
	h.sendClient(t, h.svc, "hello", "client-retry", domain.MessageOriginHuman)
	h.send(t, "later", domain.MessageOriginHuman)
	sent := awaitSentCount(t, fresh, 2)
	if got := fresh.sentTexts(); len(got) != 2 || got[0] != "hello" || got[1] != "later" {
		t.Fatalf("fresh provider got %v", got)
	}
	requireNoMemoResource(t, sent[1])
	if n := memoRequests(h.conv); n != 1 {
		t.Fatalf("memo requests = %d, want 1", n)
	}
	snapshot := h.awaitSnapshot(t, func(s sqlite.ConversationSnapshot) bool { return len(clearBoundaries(t, s.Activities)) == 1 })
	if n := len(clearBoundaries(t, snapshot.Activities)); n != 1 {
		t.Fatalf("clear boundaries = %d, want 1", n)
	}
	live := 0
	for _, turn := range snapshot.Turns {
		for _, message := range snapshot.Messages {
			if message.TurnID == turn.ID && message.Text == "hello" && turn.State != domain.TurnStateCancelled {
				live++
			}
		}
	}
	if live != 1 {
		t.Fatalf("live turns for the message = %d, want 1", live)
	}
}

func awaitFreshConversation(t *testing.T, drv *memoDriver) *fakeConversation {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if conv := drv.latest("thread-fresh-2"); conv != nil {
			return conv
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no fresh provider conversation")
	return nil
}

func TestAutoClearSecondMessageDuringClearIsCarried(t *testing.T) {
	release := make(chan struct{})
	h := newAutoClearHarness(t, autoClearOptions{memo: memoHarnessOptions{
		respond: withUsage(autoClearLargeContext, blockingMemo(release, "<ao-project-memo>carried memo</ao-project-memo>")),
	}})
	h.warm(t, autoClearLargeContext)
	h.advance(autoClearIdle)

	first := h.sendClient(t, h.svc, "first", "client-first", domain.MessageOriginHuman)
	awaitSentCount(t, h.conv, 2)
	second := h.sendClient(t, h.svc, "second", "client-second", domain.MessageOriginHuman)
	if first.State != domain.TurnStateQueued || second.State != domain.TurnStateQueued {
		t.Fatalf("sends during the auto clear = %+v, %+v; want queued", first, second)
	}
	close(release)

	fresh := awaitFreshConversation(t, h.drv)
	sent := awaitSentCount(t, fresh, 2)
	if sent[0].Text != "first" || sent[1].Text != "second" {
		t.Fatalf("fresh provider order = %v", fresh.sentTexts())
	}
	requireMemoResource(t, sent[0], "carried memo")
	requireNoMemoResource(t, sent[1])
	if got := h.conv.sentTexts(); len(got) != 2 {
		t.Fatalf("source got held messages: %v", got)
	}
}

func TestAutoClearSkipsBusyOrBlockedController(t *testing.T) {
	cases := []struct {
		name   string
		answer func(conv *fakeConversation, providerTurnID string)
	}{
		{
			name: "running turn",
			answer: func(conv *fakeConversation, providerTurnID string) {
				conv.emit(ports.ChatEvent{Kind: ports.ChatEventTurnStarted, ProviderTurnID: providerTurnID})
			},
		},
		{
			name: "approval pending",
			answer: func(conv *fakeConversation, providerTurnID string) {
				conv.emit(
					ports.ChatEvent{Kind: ports.ChatEventTurnStarted, ProviderTurnID: providerTurnID},
					ports.ChatEvent{
						Kind: ports.ChatEventApprovalRequested, ProviderTurnID: providerTurnID,
						ProviderItemID: "approval-1", RequestID: "approval-1", Summary: "Approve",
						ActivityKind: domain.ActivityKindCommand, ActivityStatus: domain.ActivityStatusPending,
						Decisions: []ports.ChatDecisionOption{{ID: "accept", Label: "Approve", Kind: ports.ChatDecisionAllowOnce}},
					},
				)
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			respond := func(conv *fakeConversation, msg ports.ChatUserMessage, providerTurnID string) {
				if msg.Text == "busy" {
					tc.answer(conv, providerTurnID)
					return
				}
				answerTurn(conv, providerTurnID, "reply to "+msg.Text, domain.TurnStateCompleted)
			}
			h := newAutoClearHarness(t, autoClearOptions{memo: memoHarnessOptions{
				respond: withUsage(autoClearLargeContext, respond),
			}})
			h.warm(t, autoClearLargeContext)
			busy := h.send(t, "busy", domain.MessageOriginHuman)
			h.awaitTurnState(t, busy.ID, domain.TurnStateRunning)
			h.advance(autoClearIdle)

			next := h.send(t, "next", domain.MessageOriginHuman)
			if next.State != domain.TurnStateQueued {
				t.Fatalf("send behind the busy turn = %+v, want queued", next)
			}
			if n := memoRequests(h.conv); n != 0 {
				t.Fatalf("memo requests = %d, want none", n)
			}
			snapshot := h.awaitSnapshot(t, func(sqlite.ConversationSnapshot) bool { return true })
			if n := len(clearBoundaries(t, snapshot.Activities)); n != 0 {
				t.Fatalf("clear boundaries = %d, want none", n)
			}
			if got := h.conv.sentTexts(); countText(got, "next") != 0 {
				t.Fatalf("next overtook the busy turn: %v", got)
			}
		})
	}
}

func TestAutoClearSkipsWorkerCodexAndDisabled(t *testing.T) {
	cases := []struct {
		name   string
		opts   autoClearOptions
		change func(*domain.LadoProjectSettings)
	}{
		{name: "worker session", opts: autoClearOptions{memo: memoHarnessOptions{kind: domain.KindWorker}}},
		{name: "codex harness", opts: autoClearOptions{harness: domain.HarnessCodex}},
		{name: "lado mode off", change: func(s *domain.LadoProjectSettings) { s.LadoMode = false }},
		{name: "setting off", change: func(s *domain.LadoProjectSettings) { s.OrchestratorAutoClear.Enabled = false }},
		{name: "no settings reader", opts: autoClearOptions{noSettings: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := tc.opts
			opts.memo.respond = withUsage(autoClearLargeContext, replyWithMemo("<ao-project-memo>m</ao-project-memo>"))
			h := newAutoClearHarness(t, opts)
			if tc.change != nil {
				h.settings.update(tc.change)
			}
			h.warm(t, autoClearLargeContext)
			h.advance(autoClearIdle)
			turn := h.send(t, "next", domain.MessageOriginHuman)
			h.requireSentOnSource(t, turn, "next", 2)
		})
	}
}

// turnReaderlessStore exposes only the chat Store contract, without the
// production store's LatestConversationTurn.
type turnReaderlessStore struct {
	chatsvc.Store
}

func TestAutoClearSkipsWithoutTurnReader(t *testing.T) {
	h := newAutoClearHarness(t, autoClearOptions{memo: memoHarnessOptions{
		respond: withUsage(autoClearLargeContext, replyWithMemo("<ao-project-memo>m</ao-project-memo>")),
	}})
	h.warm(t, autoClearLargeContext)
	h.svc.StopAll(context.Background())

	restarted := chatsvc.New(chatsvc.Options{
		Store: turnReaderlessStore{Store: h.st}, Sessions: h.st,
		Reader: fullSnapshotReader(h.st), PageReader: boundedSnapshotReader(h.st),
		Drivers: fakeRegistry{driver: h.drv.driver()}, Activity: h.activity,
		Log: slog.New(slog.DiscardHandler), NewID: sequentialIDs("nort"), Now: h.now, DataDir: h.dataDir,
	})
	restarted.SetOrchestratorAutoClearSettings(h.settings)
	cfg := h.cfg
	cfg.ProviderConversationID = "thread-1"
	if _, err := restarted.Start(context.Background(), cfg); err != nil {
		t.Fatalf("Start after restart: %v", err)
	}
	t.Cleanup(func() { _ = restarted.Stop(context.Background(), testSession) })
	resumed := h.drv.latest("thread-1")
	h.advance(autoClearIdle)

	h.sendClient(t, restarted, "next", "", domain.MessageOriginHuman)
	sent := awaitSentCount(t, resumed, 1)
	if sent[0].Text != "next" || memoRequests(resumed) != 0 {
		t.Fatalf("resumed provider got %v", resumed.sentTexts())
	}
	snapshot := h.awaitSnapshot(t, func(sqlite.ConversationSnapshot) bool { return true })
	if n := len(clearBoundaries(t, snapshot.Activities)); n != 0 {
		t.Fatalf("clear boundaries = %d, want none", n)
	}
}

func TestAutoClearSkipsNonHumanOrigins(t *testing.T) {
	cases := []struct {
		name string
		msg  ports.ChatUserMessage
	}{
		{name: "worker report", msg: ports.ChatUserMessage{Text: "report", Origin: domain.MessageOriginHuman, SenderSessionID: "p1-2"}},
		{name: "daemon", msg: ports.ChatUserMessage{Text: "report", Origin: domain.MessageOriginDaemon}},
		{name: "automation", msg: ports.ChatUserMessage{Text: "report", Origin: domain.MessageOriginAutomation}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newAutoClearHarness(t, autoClearOptions{memo: memoHarnessOptions{
				respond: withUsage(autoClearLargeContext, replyWithMemo("<ao-project-memo>m</ao-project-memo>")),
			}})
			h.warm(t, autoClearLargeContext)
			h.advance(autoClearIdle)
			turn, err := h.svc.Send(context.Background(), testSession, tc.msg)
			if err != nil {
				t.Fatalf("Send: %v", err)
			}
			h.requireSentOnSource(t, turn, "report", 2)
		})
	}
}

func TestAutoClearSkipsRightAfterManualClear(t *testing.T) {
	manualClear := func(t *testing.T) *autoClearHarness {
		h := newAutoClearHarness(t, autoClearOptions{memo: memoHarnessOptions{
			respond: withUsage(autoClearLargeContext, replyWithMemo("<ao-project-memo>manual memo</ao-project-memo>")),
		}})
		h.warm(t, autoClearLargeContext)
		result, err := h.svc.ClearContext(context.Background(), testSession)
		if err != nil || !result.Cleared || result.Memo.Status != projectmemo.ClearSaved {
			t.Fatalf("ClearContext = %+v, %v", result, err)
		}
		// Long after, the conversation still shows the old branch's turn,
		// and its stored usage is the old conversation's.
		h.advance(autoClearIdle)
		return h
	}
	requireOneManualClear := func(t *testing.T, h *autoClearHarness) {
		t.Helper()
		if n := memoRequests(h.conv); n != 1 {
			t.Fatalf("memo requests = %d, want the manual one", n)
		}
		if h.drv.latest("thread-fresh-3") != nil {
			t.Fatal("the fresh conversation was cleared again")
		}
		snapshot := h.awaitSnapshot(t, func(sqlite.ConversationSnapshot) bool { return true })
		boundaries := clearBoundaries(t, snapshot.Activities)
		if len(boundaries) != 1 {
			t.Fatalf("clear boundaries = %d, want the manual one", len(boundaries))
		}
		if detail := boundaryDetail(t, boundaries[0]); detail["trigger"] != "" {
			t.Fatalf("manual boundary detail = %+v, want no trigger", detail)
		}
	}

	t.Run("live", func(t *testing.T) {
		h := manualClear(t)
		h.send(t, "after", domain.MessageOriginHuman)
		fresh := awaitFreshConversation(t, h.drv)
		sent := awaitSentCount(t, fresh, 1)
		if sent[0].Text != "after" {
			t.Fatalf("fresh provider got %v", fresh.sentTexts())
		}
		requireMemoResource(t, sent[0], "manual memo")
		requireOneManualClear(t, h)
	})

	t.Run("hibernated", func(t *testing.T) {
		// The asleep decision reads the stored usage, which a clear keeps.
		h := manualClear(t)
		fresh := awaitFreshConversation(t, h.drv)
		restarted, calls := h.hibernate(t, func(int32) error { return nil })
		turn := h.sendClient(t, restarted, "after", "client-after", domain.MessageOriginHuman)
		if turn.State != domain.TurnStateQueued {
			t.Fatalf("cold send = %+v, want queued for the background wake", turn)
		}
		deadline := time.Now().Add(5 * time.Second)
		var resumed *fakeConversation
		for time.Now().Before(deadline) {
			if conv := h.drv.latest("thread-fresh-2"); conv != nil && conv != fresh && len(conv.sentTexts()) == 1 {
				resumed = conv
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if resumed == nil || resumed.sentTexts()[0] != "after" {
			t.Fatal("the background wake did not deliver the message to the cleared conversation")
		}
		if calls.Load() != 1 {
			t.Fatalf("wake calls = %d, want 1", calls.Load())
		}
		requireOneManualClear(t, h)
	})
}

// hibernate stops the harness service the way an update does, marks
// the session hibernated, and returns a second service whose wake callback
// runs wake before it resumes the provider conversation.
func (h *autoClearHarness) hibernate(t *testing.T, wake func(call int32) error) (*chatsvc.Service, *atomic.Int32) {
	t.Helper()
	ctx := context.Background()
	h.svc.StopAll(ctx)
	record, found, err := h.st.GetSession(ctx, testSession)
	if err != nil || !found {
		t.Fatalf("GetSession: found=%v err=%v", found, err)
	}
	// Resume the active branch's provider conversation, as a wake does.
	conversation, err := h.st.ConversationForSession(ctx, testSession)
	if err != nil {
		t.Fatalf("ConversationForSession: %v", err)
	}
	branch, err := h.st.ConversationBranch(ctx, conversation.ID, conversation.ActiveBranchID)
	if err != nil || branch.ProviderConversationID == "" {
		t.Fatalf("active branch = %+v, %v", branch, err)
	}
	provider := branch.ProviderConversationID
	at := h.now()
	if applied, err := h.st.SetSessionHibernated(ctx, testSession, record.Revision, &at); err != nil || !applied {
		t.Fatalf("SetSessionHibernated = %v, %v", applied, err)
	}
	restarted := h.newService(t)
	restarted.SetOrchestratorAutoClearSettings(h.settings)
	t.Cleanup(func() { _ = restarted.Stop(context.Background(), testSession) })
	var calls atomic.Int32
	restarted.SetWakeCallback(func(ctx context.Context, id domain.SessionID) error {
		if err := wake(calls.Add(1)); err != nil {
			return err
		}
		rec, found, err := h.st.GetSession(ctx, id)
		if err != nil || !found || rec.HibernatedAt == nil {
			return fmt.Errorf("read hibernated session: found=%v marker=%v err=%w", found, rec.HibernatedAt, err)
		}
		if cleared, err := h.st.SetSessionHibernated(ctx, id, rec.Revision, nil); err != nil || !cleared {
			return fmt.Errorf("clear hibernation: applied=%v err=%w", cleared, err)
		}
		cfg := h.cfg
		cfg.ProviderConversationID = provider
		_, err = restarted.Start(ctx, cfg)
		return err
	})
	return restarted, &calls
}

func TestAutoClearWakesHibernatedOrchestratorAndClears(t *testing.T) {
	h := newAutoClearHarness(t, autoClearOptions{memo: memoHarnessOptions{
		respond: withUsage(autoClearLargeContext, replyWithMemo("<ao-project-memo>woken memo</ao-project-memo>")),
	}})
	h.warm(t, autoClearLargeContext)
	h.advance(autoClearIdle)
	restarted, calls := h.hibernate(t, func(int32) error { return nil })

	turn := h.sendClient(t, restarted, "wake up", "client-wake", domain.MessageOriginHuman)
	if turn.ID == "" {
		t.Fatalf("send = %+v", turn)
	}
	if calls.Load() != 1 {
		t.Fatalf("wake calls after Send = %d, want one in the request", calls.Load())
	}
	fresh := awaitFreshConversation(t, h.drv)
	sent := awaitSentCount(t, fresh, 1)
	if sent[0].Text != "wake up" {
		t.Fatalf("fresh provider got %v", fresh.sentTexts())
	}
	requireMemoResource(t, sent[0], "woken memo")
	resumed := h.drv.latest("thread-1")
	if resumed == h.conv || memoRequests(resumed) != 1 || countText(resumed.sentTexts(), "wake up") != 0 {
		t.Fatalf("resumed source provider got %v", resumed.sentTexts())
	}
	snapshot := h.awaitSnapshot(t, func(s sqlite.ConversationSnapshot) bool { return len(clearBoundaries(t, s.Activities)) == 1 })
	if detail := boundaryDetail(t, clearBoundaries(t, snapshot.Activities)[0]); detail["trigger"] != "auto" {
		t.Fatalf("boundary detail = %+v", detail)
	}
	if calls.Load() != 1 {
		t.Fatalf("wake calls = %d, want 1", calls.Load())
	}
}

func TestAutoClearHibernatedWakeFailureQueuesTheMessage(t *testing.T) {
	h := newAutoClearHarness(t, autoClearOptions{memo: memoHarnessOptions{
		respond: withUsage(autoClearLargeContext, replyWithMemo("<ao-project-memo>m</ao-project-memo>")),
	}})
	h.warm(t, autoClearLargeContext)
	h.advance(autoClearIdle)
	backgroundWake := make(chan struct{})
	releaseBackground := make(chan struct{})
	restarted, calls := h.hibernate(t, func(call int32) error {
		if call == 1 {
			return errors.New("provider unavailable")
		}
		close(backgroundWake)
		<-releaseBackground
		return errors.New("provider still unavailable")
	})
	t.Cleanup(func() {
		select {
		case <-releaseBackground:
		default:
			close(releaseBackground)
		}
	})

	turn := h.sendClient(t, restarted, "cold", "client-cold", domain.MessageOriginHuman)
	if turn.ID == "" || turn.State != domain.TurnStateQueued {
		t.Fatalf("send after a failed wake = %+v, want queued", turn)
	}
	select {
	case <-backgroundWake:
	case <-time.After(5 * time.Second):
		t.Fatal("no background wake after the failed wake")
	}
	if calls.Load() != 2 {
		t.Fatalf("wake calls = %d, want the request's and the background's", calls.Load())
	}
	snapshot := h.awaitSnapshot(t, func(sqlite.ConversationSnapshot) bool { return true })
	queued := 0
	for _, message := range snapshot.Messages {
		if message.Text == "cold" {
			queued++
		}
	}
	if queued != 1 {
		t.Fatalf("messages %q = %d, want 1", "cold", queued)
	}
	if n := len(clearBoundaries(t, snapshot.Activities)); n != 0 {
		t.Fatalf("clear boundaries = %d, want none", n)
	}
	if n := memoRequests(h.conv); n != 0 {
		t.Fatalf("memo requests = %d", n)
	}
	close(releaseBackground)
}

func TestAutoClearHibernatedBelowThresholdKeepsTheQueuePath(t *testing.T) {
	h := newAutoClearHarness(t, autoClearOptions{memo: memoHarnessOptions{
		respond: withUsage(autoClearSmallContext, replyWithMemo("<ao-project-memo>m</ao-project-memo>")),
	}})
	h.warm(t, autoClearSmallContext)
	h.advance(autoClearIdle)
	release := make(chan struct{})
	restarted, calls := h.hibernate(t, func(int32) error {
		<-release
		return nil
	})

	turn := h.sendClient(t, restarted, "cold", "client-cold", domain.MessageOriginHuman)
	if turn.State != domain.TurnStateQueued {
		t.Fatalf("cold send = %+v, want queued before the wake", turn)
	}
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	var resumed *fakeConversation
	for time.Now().Before(deadline) {
		if conv := h.drv.latest("thread-1"); conv != nil && conv != h.conv && len(conv.sentTexts()) == 1 {
			resumed = conv
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if resumed == nil || resumed.sentTexts()[0] != "cold" {
		t.Fatal("the background wake did not deliver the queued message")
	}
	if calls.Load() != 1 || memoRequests(resumed) != 0 || h.drv.latest("thread-fresh-2") != nil {
		t.Fatalf("wake calls = %d, resumed got %v", calls.Load(), resumed.sentTexts())
	}
	snapshot := h.awaitSnapshot(t, func(sqlite.ConversationSnapshot) bool { return true })
	if n := len(clearBoundaries(t, snapshot.Activities)); n != 0 {
		t.Fatalf("clear boundaries = %d, want none", n)
	}
	if strings.Contains(strings.Join(resumed.sentTexts(), "|"), "<ao-project-memo>") {
		t.Fatalf("resumed provider got a memo request: %v", resumed.sentTexts())
	}
}
