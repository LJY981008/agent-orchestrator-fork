package lifecycle

import (
	"context"
	"strconv"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/sessionguard"
)

// sendChatReviewCommentBatch is sendReviewCommentBatch for a Chat session
// (#89 on top of upstream's queued Chat feedback delivery). A Chat relay
// queues a turn instead of pasting, so a send is an attempt, not delivery:
//
//   - each comment that a batch carried before is settled by reading that
//     batch's turn. Delivered marks it seen; still queued keeps it out of
//     this batch (no second paste while the first waits); a turn that failed
//     before starting lets it go again within the attempt budget.
//   - the batch's client message id is derived from the comments, their
//     signatures and their attempts, so each retry gets a new id.
//   - every comment the batch carries records that id with its signature, and
//     the map is persisted with the dedup payload so a restart settles it.
//
// A comment sent on its own before batching (upstream's sendChatReviewFeedback
// id) is settled through that id.
func (m *Manager) sendChatReviewCommentBatch(ctx context.Context, chat reviewNoticeChatStore, id domain.SessionID, prURL string, b reviewCommentBatch) (sendOnceOutcome, error) {
	m.react.mu.Lock()
	defer m.react.mu.Unlock()

	if prURL != "" && !m.react.loaded[prURL] {
		if err := m.loadPRSignaturesLocked(ctx, prURL); err != nil {
			return sendOnceAccounted, err
		}
		m.react.loaded[prURL] = true
	}

	settled := false
	queued := false
	due := make([]reviewCommentNudge, 0, len(b.comments))
	for _, c := range b.comments {
		attempts := m.react.attempts[c.key]
		if m.react.seen[c.key] != c.sig && attempts > 0 {
			delivered, waiting, err := m.chatBatchCommentState(ctx, chat, id, c, attempts)
			if err != nil {
				return sendOnceSuppressed, err
			}
			if waiting {
				queued = true
				continue
			}
			if delivered {
				m.react.seen[c.key] = c.sig
				settled = true
			}
		}
		if m.react.seen[c.key] == c.sig {
			continue
		}
		if b.maxAttempts > 0 && attempts >= b.maxAttempts {
			continue
		}
		due = append(due, c)
	}
	persist := func() error {
		if prURL == "" {
			return nil
		}
		return m.persistPRSignaturesLocked(ctx, prURL)
	}
	if len(due) == 0 {
		var err error
		if settled {
			err = persist()
		}
		if queued {
			return sendOnceSuppressed, err
		}
		return sendOnceAccounted, err
	}

	fit := reviewCommentBatchFit(due)
	sent := make([]ports.PRCommentObservation, 0, fit)
	for _, c := range due[:fit] {
		sent = append(sent, c.comment)
	}
	var omitted []ports.PRCommentObservation
	for _, c := range due[fit:] {
		omitted = append(omitted, c.comment)
	}
	clientID := chatBatchClientID(due[:fit], m.react.attempts)
	outcome, sendErr := m.guard.Nudge(ports.WithClientMessageID(ctx, clientID), id, b.message(sent, omitted))
	if outcome != sessionguard.Sent {
		if settled {
			return sendOnceSuppressed, errors.Join(sendErr, persist())
		}
		return sendOnceSuppressed, sendErr
	}
	turn, _, started, found, readErr := chat.ReviewNoticeChatDelivery(ctx, id, clientID)
	delivered := readErr == nil && chatTurnDelivered(turn, started, found)
	for _, c := range due[:fit] {
		m.react.attempts[c.key]++
		m.react.chatBatch[c.key] = chatBatchCarrier{Sig: c.sig, ClientMessageID: clientID}
		if delivered {
			m.react.seen[c.key] = c.sig
		}
	}
	if err := errors.Join(sendErr, readErr, persist()); err != nil {
		return sendOnceAccounted, err
	}
	if delivered {
		return sendOnceAccounted, nil
	}
	return sendOnceSuppressed, nil
}

// chatBatchCommentState reads the turn of the relay that last carried c:
// the batch recorded for it, or upstream's own per-comment id when no batch
// carried this signature. Caller holds m.react.mu.
func (m *Manager) chatBatchCommentState(ctx context.Context, chat reviewNoticeChatStore, id domain.SessionID, c reviewCommentNudge, attempts int) (delivered, queued bool, err error) {
	carrier, ok := m.react.chatBatch[c.key]
	if !ok || carrier.Sig != c.sig || carrier.ClientMessageID == "" {
		return chatReviewFeedbackState(ctx, chat, id, c.key, c.sig, attempts-1)
	}
	turn, _, started, found, err := chat.ReviewNoticeChatDelivery(ctx, id, carrier.ClientMessageID)
	delivered = chatTurnDelivered(turn, started, found)
	return delivered, found && !delivered && turn == domain.TurnStateQueued, err
}

// chatTurnDelivered matches chatReviewFeedbackState: a turn that started, ran,
// completed, recovered or was removed by the user reached the agent.
func chatTurnDelivered(turn domain.TurnState, started, found bool) bool {
	return found && (started || turn == domain.TurnStateRunning || turn == domain.TurnStateCompleted || turn == domain.TurnStateRecovered || turn == domain.TurnStateCancelled)
}

// chatBatchClientID names one Chat relay of a batch. It covers each carried
// comment's key, signature and attempt count, so a retry of the same comments
// is a new message while a restart rebuilding the same batch is not.
func chatBatchClientID(carried []reviewCommentNudge, attempts map[string]int) string {
	keys := make([]string, 0, len(carried))
	sigs := make([]string, 0, len(carried))
	for _, c := range carried {
		keys = append(keys, c.key)
		sigs = append(sigs, c.sig+"\x00"+strconv.Itoa(attempts[c.key]))
	}
	return reviewFeedbackClientID("batch\x00"+strings.Join(keys, "\x01"), strings.Join(sigs, "\x01"), 0)
}
