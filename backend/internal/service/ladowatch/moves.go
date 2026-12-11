package ladowatch

// LADO fork (issue #140): AO's account handoff (upstream #9053, #9130) moves
// a Chat session whose turn failed at its usage limit to another account of
// the same agent and model, and retries the turn there at once. The limit
// belongs to the account the worker left, so LADO records it there: once the
// retry turn exists (the common case, before LADO's one-minute tick), and
// also when LADO reads the failed turn in the moment between the move and
// the retry. The worker already runs on its new account, so it is not taken
// as stopped and LADO does not resume it.

import (
	"context"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// readLimit reads the usage limit a failed turn stopped at, and when the
// turn ended. A reset the message does not give comes from AO's own reading
// of the turn's limit (domain.ConversationTurn.UsageLimit) when AO has one
// after the turn's end; only without it does LADO guess.
func (s *Service) readLimit(turn domain.ConversationTurn) (limitMessage, time.Time, bool) {
	seen := turnEnd(turn)
	msg, ok := parseLimit(turn.ErrorMessage, seen, s.deps.Local, domain.LadoLimitGuessedReset)
	if !ok {
		return limitMessage{}, seen, false
	}
	if msg.Guessed && turn.UsageLimit != nil && turn.UsageLimit.ResetsAt != nil && turn.UsageLimit.ResetsAt.After(seen) {
		msg.ResetAt, msg.Guessed = turn.UsageLimit.ResetsAt.UTC(), false
	}
	return msg, seen, true
}

// accountMovedAfter returns the newest transition of the worker's session
// when it is an account move that completed after seen: the move AO made
// for a limit the session hit at seen. ok is false without Moves, for any
// other transition, and when the transition cannot be read.
func (s *Service) accountMovedAfter(ctx context.Context, w worker, seen time.Time) (domain.SessionInterfaceTransition, bool) {
	if s.deps.Moves == nil {
		return domain.SessionInterfaceTransition{}, false
	}
	move, found, err := s.deps.Moves.GetLatestSessionInterfaceTransition(ctx, w.session.ID)
	if err != nil {
		s.deps.Log.Warn("LADO could not read a worker's account move", "session", w.session.ID, "err", err)
		return domain.SessionInterfaceTransition{}, false
	}
	if !found || !move.AccountMove() || move.Phase != domain.SessionInterfaceTransitionCompleted || !move.CompletedAt.After(seen) {
		return domain.SessionInterfaceTransition{}, false
	}
	return move, true
}

// watchMovedLimit records the limit of the account a worker left: its newest
// turn retries a turn that failed at a usage limit LADO has not recorded,
// and AO moved the session to another account after that failure. A retry
// without a move (AO's own resume at the reset) records nothing, and a turn
// that cannot be read leaves the watch as it was.
func (s *Service) watchMovedLimit(ctx context.Context, w *worker, now time.Time) error {
	if s.deps.Moves == nil || s.deps.Conversations == nil {
		return nil
	}
	source, err := s.deps.Conversations.TurnByID(ctx, w.turn.RetryOfTurnID)
	if err != nil {
		s.deps.Log.Warn("LADO could not read the turn a worker retried", "session", w.session.ID,
			"turn", w.turn.RetryOfTurnID, "err", err)
		return nil
	}
	if source.State != domain.TurnStateFailed {
		return nil
	}
	msg, seen, ok := s.readLimit(source)
	if !ok || seen.Sub(w.watch.LimitSeenAt) <= sameMoment {
		return nil
	}
	move, moved := s.accountMovedAfter(ctx, *w, seen)
	if !moved {
		return nil
	}
	return s.recordMovedLimit(ctx, w, move, msg, seen, now)
}

// recordMovedLimit records the limit a worker hit at seen on the account it
// moved away from, and audits it. Its watch row keeps its state and stops
// and only remembers seen, so the same turn is not recorded again: the
// worker runs on, on its new account, and gets no alert or resume.
func (s *Service) recordMovedLimit(ctx context.Context, w *worker, move domain.SessionInterfaceTransition, msg limitMessage, seen, now time.Time) error {
	key, ok := domain.LadoAccountKey(w.session.Harness, move.SourceAccountID)
	if ok {
		// The account first: a row that failed to write leaves the turn for
		// the next tick, which records the live limit again without a notice.
		if err := s.recordAccountLimit(ctx, key, w.session, msg, now); err != nil {
			return err
		}
	}
	next := w.watch.LadoWatchLimit
	next.LimitSeenAt = seen
	if _, err := s.deps.Store.SetLadoSessionWatchLimit(ctx, w.session.ID, next, now); err != nil {
		return err
	}
	w.watch.LadoWatchLimit = next
	s.audit(ctx, "lado.limit_detected", w.session.ID, now, map[string]any{
		"task": w.task.ID, "limit": msg.Name, "resetAt": msg.ResetAt, "resetGuessed": msg.Guessed,
		"movedFrom": move.SourceAccountID, "movedTo": move.TargetAccountID,
	})
	s.deps.Log.Info("LADO recorded the usage limit of the account a worker moved away from", "task", w.task.ID,
		"session", w.session.ID, "limit", msg.Name, "reset", msg.ResetAt, "account", key, "movedTo", move.TargetAccountID)
	return nil
}
