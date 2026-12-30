package store

import (
	"context"
	"database/sql"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/gen"
)

// DecideLadoRuleProposalFiling moves an issue proposal still in d.From and
// d.FromFiling to d.To and d.Filing, with its audit event, and reports
// whether it moved: false when it is in another state or filing state, is
// not an issue proposal, or is missing. A move back to pending clears the
// decision and takes no filing state.
func (s *Store) DecideLadoRuleProposalFiling(ctx context.Context, d domain.LadoRuleProposalFilingDecision) (bool, error) {
	action := map[domain.LadoRuleProposalState]string{
		domain.LadoRuleProposalPending:    domain.LadoAuditRuleProposalReopened,
		domain.LadoRuleProposalApproved:   domain.LadoAuditRuleProposalApproved,
		domain.LadoRuleProposalRejected:   domain.LadoAuditRuleProposalRejected,
		domain.LadoRuleProposalStale:      domain.LadoAuditRuleProposalStale,
		domain.LadoRuleProposalSuperseded: domain.LadoAuditRuleProposalSuperseded,
	}[d.To]
	switch {
	case d.ID == "":
		return false, errors.New("decide LADO rule proposal filing: id is required")
	case !d.From.Valid() || !d.To.Valid():
		return false, errors.Errorf("decide LADO rule proposal filing: unknown state %q or %q", d.From, d.To)
	case !domain.ValidLadoRuleFilingState(d.FromFiling) || !domain.ValidLadoRuleFilingState(d.Filing):
		return false, errors.Errorf("decide LADO rule proposal filing: unknown filing state %q or %q", d.FromFiling, d.Filing)
	case d.To == domain.LadoRuleProposalPending && d.Filing != domain.LadoRuleFilingNone:
		return false, errors.Errorf("decide LADO rule proposal filing: a pending proposal has no filing state, not %q", d.Filing)
	case d.At.IsZero():
		return false, errors.New("decide LADO rule proposal filing: time is required")
	case d.Actor == "":
		return false, errors.New("decide LADO rule proposal filing: actor is required")
	case utf8.RuneCountInString(d.Reason) > domain.LadoRuleDecisionReasonMax:
		return false, errors.Errorf("%w: the reason is longer than %d characters",
			domain.ErrLadoRuleProposalInvalid, domain.LadoRuleDecisionReasonMax)
	}
	params := gen.DecideLadoRuleProposalFilingParams{
		State:       string(d.To),
		FilingState: d.Filing,
		ID:          string(d.ID),
		FromState:   string(d.From),
		FromFiling:  d.FromFiling,
	}
	if d.To != domain.LadoRuleProposalPending {
		params.DecidedAt = ladoNullTime(d.At)
		params.DecidedActor = d.Actor
		params.DecisionReason = d.Reason
	}
	audit := ladoRuleProposalAudit(domain.LadoAuditEvent{Actor: d.Actor}, d.ID, action, d.At,
		map[string]any{"state": d.To, "filing": d.Filing, "reason": d.Reason})
	var moved int64
	err := s.ladoRuleProposalTx(ctx, "decide LADO rule proposal filing", func(q *gen.Queries) error {
		var err error
		if moved, err = q.DecideLadoRuleProposalFiling(ctx, params); err != nil || moved == 0 {
			return err
		}
		_, err = appendLadoAuditEventTx(ctx, q, audit)
		return err
	})
	if err != nil {
		return false, err
	}
	return moved > 0, nil
}

// SetLadoRuleProposalFiling moves an approved issue proposal's filing state
// from from to to, with the task and issue ref as given (an empty one clears
// it), and reports whether it moved: false when the proposal is not an
// approved issue proposal, is in another filing state, or is missing.
func (s *Store) SetLadoRuleProposalFiling(ctx context.Context, id domain.LadoRuleProposalID, from, to string, task domain.LadoTaskID, issueRef string) (bool, error) {
	switch {
	case id == "":
		return false, errors.New("set LADO rule proposal filing: id is required")
	case !domain.ValidLadoRuleFilingState(from) || !domain.ValidLadoRuleFilingState(to):
		return false, errors.Errorf("set LADO rule proposal filing: unknown filing state %q or %q", from, to)
	case to == domain.LadoRuleFilingNone:
		return false, errors.New("set LADO rule proposal filing: an approved issue proposal has a filing state")
	}
	var moved int64
	err := s.ladoRuleProposalTx(ctx, "set LADO rule proposal filing", func(q *gen.Queries) error {
		var err error
		moved, err = q.SetLadoRuleProposalFiling(ctx, gen.SetLadoRuleProposalFilingParams{
			FilingState: to,
			TaskID:      ladoNullString(string(task)),
			IssueRef:    issueRef,
			ID:          string(id),
			FromFiling:  from,
		})
		return err
	})
	if err != nil {
		return false, err
	}
	return moved > 0, nil
}

// SetLadoRuleProposalPlan records the plan request of a proposal's task: when
// it was last asked (zero: never), how many times, and the last error.
func (s *Store) SetLadoRuleProposalPlan(ctx context.Context, id domain.LadoRuleProposalID, requestedAt time.Time, attempts int, planError string) error {
	if attempts < 0 {
		return errors.Errorf("set LADO rule proposal plan: negative attempts %d", attempts)
	}
	return s.ladoRuleProposalTx(ctx, "set LADO rule proposal plan", func(q *gen.Queries) error {
		n, err := q.SetLadoRuleProposalPlan(ctx, gen.SetLadoRuleProposalPlanParams{
			PlanRequestedAt: ladoNullTime(requestedAt),
			PlanAttempts:    int64(attempts),
			PlanError:       planError,
			ID:              string(id),
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return errors.Errorf("%w: %s", domain.ErrLadoRuleProposalNotFound, id)
		}
		return nil
	})
}

// InterruptLadoRuleProposalFilings marks every approved issue proposal still
// filing as interrupted, for a daemon that stopped in the middle, and
// returns how many.
func (s *Store) InterruptLadoRuleProposalFilings(ctx context.Context) (int, error) {
	var n int64
	err := s.ladoRuleProposalTx(ctx, "interrupt LADO rule proposal filings", func(q *gen.Queries) error {
		var err error
		n, err = q.InterruptLadoRuleProposalFilings(ctx)
		return err
	})
	if err != nil {
		return 0, err
	}
	return int(n), nil
}

// CloseLadoRuleProposalIssue writes closed_at once on an approved issue
// proposal, which frees its key, with its audit event, and reports whether
// it did: false when it is closed already, is not an approved issue
// proposal, or is missing.
func (s *Store) CloseLadoRuleProposalIssue(ctx context.Context, id domain.LadoRuleProposalID, at time.Time) (bool, error) {
	if at.IsZero() {
		return false, errors.New("close LADO rule proposal issue: time is required")
	}
	audit := ladoRuleProposalAudit(domain.LadoAuditEvent{}, id, domain.LadoAuditRuleProposalClosed, at.UTC(),
		map[string]any{"closedAt": at.UTC()})
	var moved int64
	err := s.ladoRuleProposalTx(ctx, "close LADO rule proposal issue", func(q *gen.Queries) error {
		var err error
		if moved, err = q.CloseLadoRuleProposalIssue(ctx, gen.CloseLadoRuleProposalIssueParams{
			ClosedAt: ladoNullTime(at),
			ID:       string(id),
		}); err != nil || moved == 0 {
			return err
		}
		_, err = appendLadoAuditEventTx(ctx, q, audit)
		return err
	})
	if err != nil {
		return false, err
	}
	return moved > 0, nil
}

// ReplaceLadoRuleProposal closes a pending proposal as superseded for reason
// (domain.LadoRuleSupersededReplaced, Refuted or RejudgeUnanswered) and, when
// next is not nil, stores next as InsertLadoRuleProposal does, in one
// transaction, so next may hold the old proposal's key. audit gives the
// actor, time and payload of both events; its time is required. It returns
// next as stored, or the closed proposal when next is nil. A proposal that
// is not pending is refused with domain.ErrLadoRuleProposalDecided.
func (s *Store) ReplaceLadoRuleProposal(ctx context.Context, oldID domain.LadoRuleProposalID, reason string, next *domain.LadoRuleProposal, audit domain.LadoAuditEvent) (domain.LadoRuleProposal, error) {
	switch {
	case oldID == "":
		return domain.LadoRuleProposal{}, errors.New("replace LADO rule proposal: id is required")
	case audit.At.IsZero():
		return domain.LadoRuleProposal{}, errors.New("replace LADO rule proposal: time is required")
	}
	switch reason {
	case domain.LadoRuleSupersededReplaced, domain.LadoRuleSupersededRefuted, domain.LadoRuleSupersededRejudgeUnanswered:
	default:
		return domain.LadoRuleProposal{}, errors.Errorf("%w: unknown superseded reason %q", domain.ErrLadoRuleProposalInvalid, reason)
	}
	at := audit.At.UTC()
	actor := audit.Actor
	if actor == "" {
		actor = "lado"
	}
	var (
		params  gen.InsertLadoRuleProposalParams
		created domain.LadoAuditEvent
	)
	closedPayload := map[string]any{"state": domain.LadoRuleProposalSuperseded, "reason": reason}
	if next != nil {
		var err error
		if params, created, err = ladoRuleProposalInsert(*next, domain.LadoAuditEvent{Actor: actor, At: at, Payload: audit.Payload}); err != nil {
			return domain.LadoRuleProposal{}, err
		}
		closedPayload["supersededBy"] = params.ID
	}
	closed := ladoRuleProposalAudit(domain.LadoAuditEvent{Actor: actor, Payload: audit.Payload}, oldID,
		domain.LadoAuditRuleProposalSuperseded, at, closedPayload)
	var stored domain.LadoRuleProposal
	err := s.ladoRuleProposalTx(ctx, "replace LADO rule proposal", func(q *gen.Queries) error {
		n, err := q.TransitionLadoRuleProposal(ctx, gen.TransitionLadoRuleProposalParams{
			State:          string(domain.LadoRuleProposalSuperseded),
			DecidedAt:      ladoNullTime(at),
			DecidedActor:   actor,
			DecisionReason: reason,
			ID:             string(oldID),
		})
		if err != nil {
			return err
		}
		row, err := q.GetLadoRuleProposal(ctx, string(oldID))
		if errors.Is(err, sql.ErrNoRows) {
			return errors.Errorf("%w: %s", domain.ErrLadoRuleProposalNotFound, oldID)
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return errors.Errorf("%w: %s is %s", domain.ErrLadoRuleProposalDecided, oldID, row.State)
		}
		if _, err := appendLadoAuditEventTx(ctx, q, closed); err != nil {
			return err
		}
		if next == nil {
			stored, err = ladoRuleProposalFromGen(row)
			return err
		}
		stored, err = insertLadoRuleProposalTx(ctx, q, params, created)
		return err
	})
	if err != nil {
		return domain.LadoRuleProposal{}, err
	}
	return stored, nil
}

// CountLadoRuleRejudgeAttempt adds one to the rejudge attempts of each
// pending proposal of ids; the others are left alone.
func (s *Store) CountLadoRuleRejudgeAttempt(ctx context.Context, ids []domain.LadoRuleProposalID) error {
	if len(ids) == 0 {
		return nil
	}
	raw := make([]string, len(ids))
	for i, id := range ids {
		raw[i] = string(id)
	}
	return s.ladoRuleProposalTx(ctx, "count LADO rule rejudge attempt", func(q *gen.Queries) error {
		_, err := q.CountLadoRuleRejudgeAttempt(ctx, raw)
		return err
	})
}

// ListLadoRuleConversationMessages returns the messages the developer wrote
// in the project's chats since a time, newest first: user messages from a
// human, not sent by another session or host, not a continuation, and not an
// answer the Ask list sent (domain.LadoAskAnswerHeads).
func (s *Store) ListLadoRuleConversationMessages(ctx context.Context, projectID domain.ProjectID, since time.Time) ([]domain.LadoRuleConversationMessage, error) {
	heads := domain.LadoAskAnswerHeads()
	rows, err := s.qr.ListLadoRuleConversationMessages(ctx, gen.ListLadoRuleConversationMessagesParams{
		ProjectID:          &projectID,
		Since:              since.UTC(),
		AskAnswerPattern:   heads[0] + "%",
		AskAnswerPatternEn: heads[1] + "%",
	})
	if err != nil {
		return nil, errors.Errorf("list LADO rule conversation messages of project %s: %w", projectID, err)
	}
	out := make([]domain.LadoRuleConversationMessage, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.LadoRuleConversationMessage{
			ID:             row.ID,
			ConversationID: row.ConversationID,
			SessionID:      domain.SessionID(row.SessionID),
			TaskID:         domain.LadoTaskID(row.TaskID),
			Text:           row.Text,
			CreatedAt:      row.CreatedAt.UTC(),
		})
	}
	return out, nil
}
