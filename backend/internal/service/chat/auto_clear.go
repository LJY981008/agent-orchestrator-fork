package chat

import (
	"context"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// LADO fork (#186): the orchestrator auto clear. When a person writes to a
// LADO-mode Claude orchestrator chat that has been idle longer than the
// project's limit and holds more context than its token limit, AO first asks
// for the project memo, clears the conversation, and sends the message as the
// new conversation's first turn. Resuming a large conversation after the
// prompt cache expired rewrites the whole context to the cache; the clear
// keeps that cost to the memo request.
//
// The message is recorded as a durable queued turn before the clear starts,
// and the request returns at once. The clear runs detached under the memo
// hold, carries the message to the new branch (":after-clear"), or, when the
// memo is not saved, lifts the hold so the message goes out on the source.

// OrchestratorAutoClearSettings reads the project settings that switch and
// tune the auto clear. The daemon passes the store.
type OrchestratorAutoClearSettings interface {
	LadoProjectSettings(ctx context.Context, projectID domain.ProjectID) (domain.LadoProjectSettings, error)
}

// SetOrchestratorAutoClearSettings installs the settings reader. Without one
// the auto clear is off.
func (s *Service) SetOrchestratorAutoClearSettings(reader OrchestratorAutoClearSettings) {
	s.autoClearSettings = reader
}

// autoClearTurnReader is the narrow turn reader production stores provide
// (see promptSuggestionTurnReader). A store without it never auto clears.
type autoClearTurnReader interface {
	LatestConversationTurn(ctx context.Context, conversationID string) (domain.ConversationTurn, error)
}

// autoClearCandidate is the part of the decision that reads nothing: a
// person's message to a Claude orchestrator with a project, and a reader.
func (s *Service) autoClearCandidate(record domain.SessionRecord, msg ports.ChatUserMessage) bool {
	if s.autoClearSettings == nil || s.memos == nil {
		return false
	}
	if ladoMessageOrigin(msg) != ports.SendOriginHuman {
		return false
	}
	return record.Kind == domain.KindOrchestrator && record.ProjectID != "" &&
		record.Harness == domain.HarnessClaudeCode
}

// autoClearDue decides whether this message clears the conversation first.
// Any failed read means no: the message then goes out as usual.
func (s *Service) autoClearDue(
	ctx context.Context,
	record domain.SessionRecord,
	conversation domain.ConversationRecord,
	usedTokens int64,
	msg ports.ChatUserMessage,
) bool {
	if !s.autoClearCandidate(record, msg) || conversation.LatestSequence <= 0 {
		return false
	}
	settings, err := s.autoClearSettings.LadoProjectSettings(ctx, record.ProjectID)
	if err != nil {
		s.log.Warn("chat auto clear: read project settings", "session", record.ID, "error", err)
		return false
	}
	limits := settings.OrchestratorAutoClear
	if !settings.LadoMode || !limits.Enabled || usedTokens <= limits.ContextTokens {
		return false
	}
	reader, ok := s.store.(autoClearTurnReader)
	if !ok {
		return false
	}
	latest, err := reader.LatestConversationTurn(ctx, conversation.ID)
	if err != nil {
		if !errors.Is(err, domain.ErrNoConversationTurn) {
			s.log.Warn("chat auto clear: read latest turn", "session", record.ID, "error", err)
		}
		return false
	}
	if latest.State == domain.TurnStateQueued || latest.State == domain.TurnStateRunning {
		return false
	}
	onActiveBranch, err := s.turnOnActiveBranch(ctx, conversation, latest)
	if err != nil {
		s.log.Warn("chat auto clear: read active branch", "session", record.ID, "error", err)
		return false
	}
	if !onActiveBranch {
		// Right after a clear the latest turn is the old branch's, and so is
		// the usage: it must not clear the fresh conversation again.
		return false
	}
	if s.now().Sub(autoClearIdleSince(latest)) <= time.Duration(limits.IdleMinutes)*time.Minute {
		return false
	}
	if msg.ClientMessageID != "" {
		// A retry of a recorded message is answered by the usual duplicate
		// handling, not by a second clear.
		_, found, err := s.store.ConversationMessageByClientID(ctx, conversation.ID, msg.ClientMessageID)
		if err != nil || found {
			return false
		}
	}
	return true
}

// turnOnActiveBranch reports whether turn was recorded on the conversation's
// active branch. A turn without a branch id counts when it came after the
// branch was created.
func (s *Service) turnOnActiveBranch(ctx context.Context, conversation domain.ConversationRecord, turn domain.ConversationTurn) (bool, error) {
	if turn.BranchID != "" {
		return turn.BranchID == conversation.ActiveBranchID, nil
	}
	branch, err := s.store.ConversationBranch(ctx, conversation.ID, conversation.ActiveBranchID)
	if err != nil {
		return false, err
	}
	return !turn.RequestedAt.Before(branch.CreatedAt), nil
}

// autoClearIdleSince is when the conversation last called the provider: the
// prompt cache's time to live runs from there.
func autoClearIdleSince(turn domain.ConversationTurn) time.Time {
	if turn.CompletedAt != nil {
		return *turn.CompletedAt
	}
	if turn.StartedAt != nil {
		return *turn.StartedAt
	}
	return turn.RequestedAt
}

// contextUsed is the context occupancy the controller last saw.
func (c *Controller) contextUsed() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.usage.ContextUsed
}

// tryAutoClearSend is path A, a live controller. handled reports that the
// message was taken here: turn and err are then Send's answer. When the clear
// is not due, or the controller is busy, it returns handled false and the
// caller sends as usual.
func (s *Service) tryAutoClearSend(
	ctx context.Context,
	record domain.SessionRecord,
	controller *Controller,
	msg ports.ChatUserMessage,
) (turn domain.ConversationTurn, handled bool, err error) {
	if !s.autoClearCandidate(record, msg) {
		return domain.ConversationTurn{}, false, nil
	}
	if _, ok := s.clearMemoProject(controller); !ok {
		return domain.ConversationTurn{}, false, nil
	}
	conversation, err := s.store.ConversationForSession(ctx, record.ID)
	if err != nil || conversation.ID != controller.conversation.ID {
		return domain.ConversationTurn{}, false, nil //nolint:nilerr // An unreadable conversation sends as usual, without a clear.
	}
	if !s.autoClearDue(ctx, record, conversation, controller.contextUsed(), msg) {
		return domain.ConversationTurn{}, false, nil
	}
	// Another clear, edit or restart owns the gate: send as usual.
	gate := s.controllerGate(domain.SessionConversationOwner(record.ID))
	if !gate.tryLock() {
		return domain.ConversationTurn{}, false, nil
	}
	// The hold refuses a running or waiting turn, a compaction and queued
	// work, which keeps the clear off a blocked or busy conversation.
	if err := controller.beginMemoHold(ctx); err != nil {
		gate.unlock()
		return domain.ConversationTurn{}, false, nil //nolint:nilerr // A busy or blocked controller sends as usual, without a clear.
	}
	// The message is durable before the clear starts: under the hold it is
	// recorded as a queued turn that the clear carries to the new branch.
	turn, err = controller.Send(ctx, msg)
	if err != nil || turn.ID == "" {
		controller.releaseMemoHold()
		gate.unlock()
		return turn, true, err
	}
	s.log.Info("chat auto clear: clearing an idle orchestrator conversation before the message",
		"session", record.ID, "contextUsed", controller.contextUsed(), "turn", turn.ID)
	lease := controller.beginOperation()
	s.autoClears.Add(1)
	clearCtx := context.WithoutCancel(ctx)
	go func() {
		defer s.autoClears.Done()
		defer gate.unlock()
		defer lease()
		if _, err := s.clearContext(clearCtx, record.ID, clearOptions{
			trigger: clearTriggerAuto, abortOnMemoFailure: true, held: controller,
		}); err != nil {
			s.log.Warn("chat auto clear: clear failed; the message stays on the conversation",
				"session", record.ID, "error", err)
		}
	}()
	return turn, true, nil
}

// autoClearDueAsleep is path B's decision for a hibernated session, made from
// stored state before any wake: the conversation's last usage and turn.
func (s *Service) autoClearDueAsleep(ctx context.Context, record domain.SessionRecord, msg ports.ChatUserMessage) bool {
	if !s.autoClearCandidate(record, msg) {
		return false
	}
	conversation, err := s.store.ConversationForSession(ctx, record.ID)
	if err != nil || conversation.Usage == nil {
		return false
	}
	return s.autoClearDue(ctx, record, conversation, conversation.Usage.ContextUsed, msg)
}

// wakeForAutoClear is path B: a hibernated orchestrator (stopped for an update
// or a version refresh) is woken in the request when the clear is due, so the
// live path can clear before the message. It reports whether the session is
// awake. A failed wake keeps the usual queue path: the message is not lost,
// only the clear is skipped.
func (s *Service) wakeForAutoClear(ctx context.Context, record domain.SessionRecord, msg ports.ChatUserMessage) (domain.SessionRecord, bool, error) {
	if record.HibernatedAt == nil || record.ProvisionState.IsProvisioning() {
		return record, false, nil
	}
	if !s.autoClearDueAsleep(ctx, record, msg) {
		return record, false, nil
	}
	if err := s.wakeHibernated(ctx, record.ID); err != nil {
		s.log.Warn("chat auto clear: wake failed; queueing the message without a clear",
			"session", record.ID, "error", err)
		latest, readErr := s.requireChatSession(ctx, record.ID)
		if readErr != nil {
			return record, false, readErr
		}
		return latest, false, nil
	}
	if version, switched := s.takeVersionSwitch(record.ID); switched {
		s.observeVersionSwitch(record.ID, version, "succeeded")
	}
	latest, err := s.requireChatSession(ctx, record.ID)
	if err != nil {
		return record, false, err
	}
	return latest, latest.HibernatedAt == nil, nil
}
