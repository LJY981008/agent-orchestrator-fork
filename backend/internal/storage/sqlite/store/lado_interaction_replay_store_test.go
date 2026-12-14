package store_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

// LADO #105: a chat host replays an approval or question it already asked
// after a reconnect. The replay must never collide, never reopen a request
// that settled in the same turn, and never swallow a genuinely new request a
// provider sent under a reused id in another turn.

func ladoReplayActivity(t *testing.T, s *sqlite.Store, conversation, requestID string) domain.ConversationActivity {
	t.Helper()
	snapshot, err := s.LoadConversationSnapshot(context.Background(), conversation)
	if err != nil {
		t.Fatalf("LoadConversationSnapshot: %v", err)
	}
	var found []domain.ConversationActivity
	for _, activity := range snapshot.Activities {
		if activity.RequestID == requestID {
			found = append(found, activity)
		}
	}
	if len(found) != 1 {
		t.Fatalf("rows for request %q = %d, want 1 (%+v)", requestID, len(found), found)
	}
	return found[0]
}

func ladoAdoptTurn(t *testing.T, s *sqlite.Store, session domain.SessionID, conversation, turnID, providerTurnID string) {
	t.Helper()
	if err := s.AdoptProviderTurn(context.Background(), conversation, session, "gen-1",
		turnID, providerTurnID, histClock); err != nil {
		t.Fatalf("AdoptProviderTurn %s: %v", providerTurnID, err)
	}
}

func ladoPendingApproval(requestID, summary string) domain.ConversationActivity {
	return domain.ConversationActivity{
		ID: "approval-" + summary, Kind: domain.ActivityKindApproval, Status: domain.ActivityStatusPending,
		Summary: summary, RequestID: requestID, ProviderItemID: requestID,
		Detail: []byte(`{"message":"` + summary + `"}`),
	}
}

// (a) A pending approval replayed by provider item refreshes the one row.
func TestLadoInteractionReplayRefreshesPendingApproval(t *testing.T) {
	s, session, conversation := conversationFixture(t)
	ctx := context.Background()
	ladoAdoptTurn(t, s, session, conversation, "turn-1", "pt-1")
	if err := s.UpsertActivity(ctx, conversation, "pt-1", ladoPendingApproval("0", "first"), histClock); err != nil {
		t.Fatalf("UpsertActivity: %v", err)
	}
	if err := s.UpsertActivity(ctx, conversation, "pt-1", ladoPendingApproval("0", "replayed"), histClock.Add(time.Minute)); err != nil {
		t.Fatalf("replayed UpsertActivity: %v", err)
	}
	got := ladoReplayActivity(t, s, conversation, "0")
	if got.Status != domain.ActivityStatusPending || got.Summary != "replayed" {
		t.Fatalf("after replay: status=%q summary=%q, want pending/replayed", got.Status, got.Summary)
	}
}

// (b) A resolved approval replayed in the same turn, or with no turn, stays
// resolved and keeps the decision it was answered with.
func TestLadoInteractionReplayKeepsResolvedApprovalInSameTurn(t *testing.T) {
	for _, replayTurn := range []string{"pt-1", ""} {
		t.Run("turn="+replayTurn, func(t *testing.T) {
			s, session, conversation := conversationFixture(t)
			ctx := context.Background()
			ladoAdoptTurn(t, s, session, conversation, "turn-1", "pt-1")
			if err := s.UpsertActivity(ctx, conversation, "pt-1", ladoPendingApproval("0", "first"), histClock); err != nil {
				t.Fatalf("UpsertActivity: %v", err)
			}
			if err := s.ResolveApproval(ctx, conversation, "0", `{"decision":"allow"}`, histClock.Add(time.Minute)); err != nil {
				t.Fatalf("ResolveApproval: %v", err)
			}
			if err := s.UpsertActivity(ctx, conversation, replayTurn, ladoPendingApproval("0", "replayed"), histClock.Add(2*time.Minute)); err != nil {
				t.Fatalf("replayed UpsertActivity: %v", err)
			}
			got := ladoReplayActivity(t, s, conversation, "0")
			if got.Status != domain.ActivityStatusResolved {
				t.Fatalf("after replay: status=%q, want resolved", got.Status)
			}
			if !strings.Contains(string(got.Detail), `"decision":"allow"`) || got.Summary != "first" {
				t.Fatalf("after replay: summary=%q detail=%s, want the answered row untouched", got.Summary, got.Detail)
			}
			pending, err := s.HasPendingConversationInteractions(ctx, conversation)
			if err != nil || pending {
				t.Fatalf("HasPendingConversationInteractions = %v, %v; want false", pending, err)
			}
		})
	}
}

// (c) An approval a dead controller failed stays failed when replayed.
func TestLadoInteractionReplayKeepsFailedApprovalInSameTurn(t *testing.T) {
	s, session, conversation := conversationFixture(t)
	ctx := context.Background()
	ladoAdoptTurn(t, s, session, conversation, "turn-1", "pt-1")
	if err := s.UpsertActivity(ctx, conversation, "pt-1", ladoPendingApproval("0", "first"), histClock); err != nil {
		t.Fatalf("UpsertActivity: %v", err)
	}
	if err := s.FailPendingApprovals(ctx, conversation, histClock.Add(time.Minute)); err != nil {
		t.Fatalf("FailPendingApprovals: %v", err)
	}
	if err := s.UpsertActivity(ctx, conversation, "pt-1", ladoPendingApproval("0", "replayed"), histClock.Add(2*time.Minute)); err != nil {
		t.Fatalf("replayed UpsertActivity: %v", err)
	}
	if got := ladoReplayActivity(t, s, conversation, "0"); got.Status != domain.ActivityStatusFailed {
		t.Fatalf("after replay: status=%q, want failed", got.Status)
	}
}

// (d) A question that carries a provider item (the Codex shape) stays
// resolved when the same turn replays it.
func TestLadoInteractionReplayKeepsResolvedProviderItemQuestion(t *testing.T) {
	s, session, conversation := conversationFixture(t)
	ctx := context.Background()
	ladoAdoptTurn(t, s, session, conversation, "turn-1", "pt-1")
	question := domain.ConversationActivity{
		ID: "question", Kind: domain.ActivityKindUserInput, Status: domain.ActivityStatusPending,
		Summary: "Questions", RequestID: "7", ProviderItemID: "7",
		Detail: []byte(`{"inputMode":"form","message":"Questions"}`),
	}
	if err := s.UpsertActivity(ctx, conversation, "pt-1", question, histClock); err != nil {
		t.Fatalf("UpsertActivity: %v", err)
	}
	if err := s.ResolveApproval(ctx, conversation, "7", `{"action":"accept"}`, histClock.Add(time.Minute)); err != nil {
		t.Fatalf("ResolveApproval: %v", err)
	}
	replay := question
	replay.ID = "question-replay"
	if err := s.UpsertActivity(ctx, conversation, "pt-1", replay, histClock.Add(2*time.Minute)); err != nil {
		t.Fatalf("replayed UpsertActivity: %v", err)
	}
	got := ladoReplayActivity(t, s, conversation, "7")
	if got.Status != domain.ActivityStatusResolved || !strings.Contains(string(got.Detail), `"action":"accept"`) {
		t.Fatalf("after replay: status=%q detail=%s, want resolved with the answer", got.Status, got.Detail)
	}
}

// (e) The issue's shape: an ACP question with only a request id, replayed
// twice, never trips the (conversation_id, request_id) index.
func TestLadoInteractionReplayACPQuestionTwiceKeepsOneRow(t *testing.T) {
	s, _, conversation := conversationFixture(t)
	ctx := context.Background()
	question := domain.ConversationActivity{
		ID: "question", Kind: domain.ActivityKindUserInput, Status: domain.ActivityStatusPending,
		Summary: "Questions", RequestID: "acp-request:host:3",
		Detail: []byte(`{"inputMode":"form","message":"Questions"}`),
	}
	for i := range 3 {
		replay := question
		if i > 0 {
			replay.ID = "question-replay"
		}
		if err := s.UpsertActivity(ctx, conversation, "", replay, histClock.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatalf("UpsertActivity #%d: %v", i, err)
		}
	}
	if got := ladoReplayActivity(t, s, conversation, "acp-request:host:3"); got.Status != domain.ActivityStatusPending {
		t.Fatalf("after replay: status=%q, want pending", got.Status)
	}
}

// (f) A provider that reuses a request id in a different turn (a restarted
// Codex app-server numbering JSON-RPC ids from zero) sends a new request; the
// guard must not swallow it.
func TestLadoInteractionReplayReusedIDInAnotherTurnReopens(t *testing.T) {
	s, session, conversation := conversationFixture(t)
	ctx := context.Background()
	ladoAdoptTurn(t, s, session, conversation, "turn-1", "pt-1")
	ladoAdoptTurn(t, s, session, conversation, "turn-2", "pt-2")
	if err := s.UpsertActivity(ctx, conversation, "pt-1", ladoPendingApproval("0", "first"), histClock); err != nil {
		t.Fatalf("UpsertActivity: %v", err)
	}
	if err := s.ResolveApproval(ctx, conversation, "0", `{"decision":"allow"}`, histClock.Add(time.Minute)); err != nil {
		t.Fatalf("ResolveApproval: %v", err)
	}
	if err := s.UpsertActivity(ctx, conversation, "pt-2", ladoPendingApproval("0", "second"), histClock.Add(2*time.Minute)); err != nil {
		t.Fatalf("new-turn UpsertActivity: %v", err)
	}
	got := ladoReplayActivity(t, s, conversation, "0")
	if got.Status != domain.ActivityStatusPending || got.Summary != "second" {
		t.Fatalf("after new-turn request: status=%q summary=%q, want pending/second", got.Status, got.Summary)
	}
	pending, err := s.HasPendingConversationInteractions(ctx, conversation)
	if err != nil || !pending {
		t.Fatalf("HasPendingConversationInteractions = %v, %v; want true", pending, err)
	}
}

// (g) A pending request named for a provider turn AO has no row for is not a
// replay either: only a request with no turn at all is read as one, so a
// reused id the store cannot place still reopens and stays answerable.
func TestLadoInteractionReplayUnknownTurnReopens(t *testing.T) {
	s, session, conversation := conversationFixture(t)
	ctx := context.Background()
	ladoAdoptTurn(t, s, session, conversation, "turn-1", "pt-1")
	if err := s.UpsertActivity(ctx, conversation, "pt-1", ladoPendingApproval("0", "first"), histClock); err != nil {
		t.Fatalf("UpsertActivity: %v", err)
	}
	if err := s.ResolveApproval(ctx, conversation, "0", `{"decision":"allow"}`, histClock.Add(time.Minute)); err != nil {
		t.Fatalf("ResolveApproval: %v", err)
	}
	if err := s.UpsertActivity(ctx, conversation, "pt-unknown", ladoPendingApproval("0", "second"), histClock.Add(2*time.Minute)); err != nil {
		t.Fatalf("unknown-turn UpsertActivity: %v", err)
	}
	got := ladoReplayActivity(t, s, conversation, "0")
	if got.Status != domain.ActivityStatusPending || got.Summary != "second" {
		t.Fatalf("after unknown-turn request: status=%q summary=%q, want pending/second", got.Status, got.Summary)
	}
}

// (h) The Codex shape the review named: an MCP tool approval stored with no
// turn (turnId null) and answered, then a restarted app-server reusing its id
// for a new approval that names the turn in flight. That is a new request, so
// it reopens rather than being read as a turn-less replay.
func TestLadoInteractionReplayTurnlessRowReusedByATurnReopens(t *testing.T) {
	s, session, conversation := conversationFixture(t)
	ctx := context.Background()
	ladoAdoptTurn(t, s, session, conversation, "turn-2", "pt-2")
	if err := s.UpsertActivity(ctx, conversation, "", ladoPendingApproval("0", "first"), histClock); err != nil {
		t.Fatalf("UpsertActivity: %v", err)
	}
	if err := s.ResolveApproval(ctx, conversation, "0", `{"decision":"allow"}`, histClock.Add(time.Minute)); err != nil {
		t.Fatalf("ResolveApproval: %v", err)
	}
	if err := s.UpsertActivity(ctx, conversation, "pt-2", ladoPendingApproval("0", "second"), histClock.Add(2*time.Minute)); err != nil {
		t.Fatalf("reused-id UpsertActivity: %v", err)
	}
	got := ladoReplayActivity(t, s, conversation, "0")
	if got.Status != domain.ActivityStatusPending || got.Summary != "second" {
		t.Fatalf("after reused id: status=%q summary=%q, want pending/second", got.Status, got.Summary)
	}
	pending, err := s.HasPendingConversationInteractions(ctx, conversation)
	if err != nil || !pending {
		t.Fatalf("HasPendingConversationInteractions = %v, %v; want true", pending, err)
	}
}
