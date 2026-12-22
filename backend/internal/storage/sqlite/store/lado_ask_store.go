package store

// LADO fork: the Ask list's reads and its records (issue #129). The open
// questions are not stored; service ladoask works them out from these reads.
// The queries cut the sessions to client request ids under "lado:"; each read
// here then keeps only those domain.IsLadoAskWorkerClientRequestID accepts,
// the same test the report coordinator's Brief hook applies.

import (
	"context"
	"database/sql"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/gen"
)

// AddLadoAskAnswer records an answer the Ask list delivered or a question it
// moved to resolved, with the audit event, in one transaction. A record
// Validate refuses is refused with domain.ErrLadoAskInvalid.
func (s *Store) AddLadoAskAnswer(ctx context.Context, answer domain.LadoAskAnswer, audit domain.LadoAuditEvent) error {
	if err := answer.Validate(); err != nil {
		return err
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	return s.inTx(ctx, "add LADO ask answer", func(q *gen.Queries) error {
		if err := q.InsertLadoAskAnswer(ctx, gen.InsertLadoAskAnswerParams{
			ID:        answer.ID,
			ProjectID: string(answer.ProjectID),
			SessionID: string(answer.SessionID),
			AskKey:    answer.AskKey,
			Kind:      string(answer.Kind),
			Outcome:   string(answer.Outcome),
			TaskID:    string(answer.TaskID),
			Issue:     int64(answer.Issue),
			Question:  answer.Question,
			Answer:    answer.Answer,
			CreatedAt: answer.CreatedAt.UTC(),
		}); err != nil {
			return err
		}
		_, err := appendLadoAuditEventTx(ctx, q, audit)
		return err
	})
}

// LadoAskAnswersByProject returns the records of a project since a time,
// newest first, at most limit of them.
func (s *Store) LadoAskAnswersByProject(ctx context.Context, project domain.ProjectID, since time.Time, limit int) ([]domain.LadoAskAnswer, error) {
	rows, err := s.qr.ListLadoAskAnswersByProject(ctx, gen.ListLadoAskAnswersByProjectParams{
		ProjectID: string(project), Since: since.UTC(), RowLimit: int64(limit),
	})
	if err != nil {
		return nil, errors.Errorf("list LADO ask answers of project %s: %w", project, err)
	}
	return ladoAskAnswersFromGen(rows), nil
}

// LadoAskAnswersBySession returns every record of a session, oldest first.
func (s *Store) LadoAskAnswersBySession(ctx context.Context, session domain.SessionID) ([]domain.LadoAskAnswer, error) {
	rows, err := s.qr.ListLadoAskAnswersBySession(ctx, string(session))
	if err != nil {
		return nil, errors.Errorf("list LADO ask answers of session %s: %w", session, err)
	}
	return ladoAskAnswersFromGen(rows), nil
}

// LadoAskSessions returns the Ask workers of a project
// (domain.IsLadoAskWorkerClientRequestID) that are alive or changed since a
// time, oldest first.
func (s *Store) LadoAskSessions(ctx context.Context, project domain.ProjectID, since time.Time) ([]domain.LadoAskSession, error) {
	rows, err := s.qr.ListLadoAskSessions(ctx, gen.ListLadoAskSessionsParams{ProjectID: &project, Since: since.UTC()})
	if err != nil {
		return nil, errors.Errorf("list LADO ask sessions of project %s: %w", project, err)
	}
	sessions := make([]domain.LadoAskSession, 0, len(rows))
	for _, row := range rows {
		if !domain.IsLadoAskWorkerClientRequestID(row.ClientRequestID) {
			continue
		}
		session := domain.LadoAskSession{
			ID:              row.ID,
			DisplayName:     row.DisplayName,
			Harness:         row.Harness,
			ClientRequestID: row.ClientRequestID,
			Activity:        row.ActivityState,
			IsTerminated:    row.IsTerminated,
			CreatedAt:       row.CreatedAt,
			UpdatedAt:       row.UpdatedAt,
		}
		if row.ProjectID != nil {
			session.ProjectID = *row.ProjectID
		}
		sessions = append(sessions, session)
	}
	return sessions, nil
}

// LadoAskReports returns the needs_input, checkpoint, stuck and done reports
// of a project's Ask workers since a time, oldest first. The reports carry
// no outputs.
func (s *Store) LadoAskReports(ctx context.Context, project domain.ProjectID, since time.Time) ([]domain.ReportRecord, error) {
	rows, err := s.qr.ListLadoAskReports(ctx, gen.ListLadoAskReportsParams{ProjectID: string(project), Since: since.UTC()})
	if err != nil {
		return nil, errors.Errorf("list LADO ask reports of project %s: %w", project, err)
	}
	reports := make([]domain.ReportRecord, 0, len(rows))
	for _, row := range rows {
		if domain.IsLadoAskWorkerClientRequestID(row.ClientRequestID) {
			reports = append(reports, reportFromGen(row.Report))
		}
	}
	return reports, nil
}

// LadoAskPendingActivities returns the pending approval and input requests
// of the chats of a project's Ask workers, oldest first, each with its
// session.
func (s *Store) LadoAskPendingActivities(ctx context.Context, project domain.ProjectID) ([]domain.LadoAskPendingActivity, error) {
	rows, err := s.qr.ListLadoAskPendingRequests(ctx, &project)
	if err != nil {
		return nil, errors.Errorf("list LADO ask pending requests of project %s: %w", project, err)
	}
	pending := make([]domain.LadoAskPendingActivity, 0, len(rows))
	for _, row := range rows {
		if domain.IsLadoAskWorkerClientRequestID(row.ClientRequestID) {
			pending = append(pending, domain.LadoAskPendingActivity{
				SessionID: row.AskSessionID,
				Activity:  activityToDomain(row.ConversationActivity),
			})
		}
	}
	return pending, nil
}

// LadoAskRelaysDelivered returns the relays of a project that reached their
// worker since a time, oldest first.
func (s *Store) LadoAskRelaysDelivered(ctx context.Context, project domain.ProjectID, since time.Time) ([]domain.LadoAskRelayDelivery, error) {
	rows, err := s.qr.ListLadoAskRelaysDelivered(ctx, gen.ListLadoAskRelaysDeliveredParams{
		ProjectID: string(project), Since: sql.NullTime{Time: since.UTC(), Valid: true},
	})
	if err != nil {
		return nil, errors.Errorf("list LADO ask relays of project %s: %w", project, err)
	}
	relays := make([]domain.LadoAskRelayDelivery, 0, len(rows))
	for _, row := range rows {
		if row.DeliveredAt.Valid {
			relays = append(relays, domain.LadoAskRelayDelivery{
				SessionID: domain.SessionID(row.WorkerSessionID), DeliveredAt: row.DeliveredAt.Time,
			})
		}
	}
	return relays, nil
}

// LatestLadoAskUserMessageAt returns when the developer last wrote to a
// session's chat: the newest user message from a human or sent in the
// developer's name (authored_by_user), leaving out the answers the Ask list
// sent itself (domain.LadoAskAnswerHeads), which must not close the worker's
// other questions. It reports false when there is none.
func (s *Store) LatestLadoAskUserMessageAt(ctx context.Context, session domain.SessionID) (time.Time, bool, error) {
	heads := domain.LadoAskAnswerHeads()
	at, err := s.qr.LatestLadoAskUserMessageAt(ctx, gen.LatestLadoAskUserMessageAtParams{
		SessionID:          &session,
		AskAnswerPattern:   heads[0] + "%",
		AskAnswerPatternEn: heads[1] + "%",
	})
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, errors.Errorf("read latest developer message of session %s: %w", session, err)
	}
	return at, true, nil
}

func ladoAskAnswersFromGen(rows []gen.LadoAskAnswer) []domain.LadoAskAnswer {
	answers := make([]domain.LadoAskAnswer, 0, len(rows))
	for _, row := range rows {
		answers = append(answers, domain.LadoAskAnswer{
			ID:        row.ID,
			ProjectID: domain.ProjectID(row.ProjectID),
			SessionID: domain.SessionID(row.SessionID),
			AskKey:    row.AskKey,
			Kind:      domain.LadoAskKind(row.Kind),
			Outcome:   domain.LadoAskOutcome(row.Outcome),
			TaskID:    domain.LadoTaskID(row.TaskID),
			Issue:     int(row.Issue),
			Question:  row.Question,
			Answer:    row.Answer,
			CreatedAt: row.CreatedAt,
		})
	}
	return answers
}
