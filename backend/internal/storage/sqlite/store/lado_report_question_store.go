package store

// LADO fork: questions that do not block the work (issue #191). A LADO
// worker's done report and its questions go in one transaction; the report
// is inserted by upstream's insertReportTx, so a report written here is the
// same as one CreateReport writes. The developer's answer to a question is
// recorded with its audit event and the orchestrator notice in one
// transaction, so the notice is queued exactly once.

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/gen"
)

// CreateReportWithLadoQuestions persists one validated report, its outputs
// and its questions in one transaction. Each question takes the report's id;
// a question the session already has open with the same text is not added
// again. It returns the report as CreateReport would and the questions that
// were added.
func (s *Store) CreateReportWithLadoQuestions(ctx context.Context, rec domain.ReportRecord, questions []domain.LadoReportQuestion) (domain.ReportRecord, []domain.LadoReportQuestion, error) {
	if err := rec.Validate(); err != nil {
		return domain.ReportRecord{}, nil, err
	}
	for i := range questions {
		questions[i].ReportID = rec.ID
		if err := questions[i].Validate(); err != nil {
			return domain.ReportRecord{}, nil, err
		}
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return domain.ReportRecord{}, nil, err
	}
	defer s.writeMu.Unlock()
	var row gen.Report
	var added []domain.LadoReportQuestion
	err := s.inTx(ctx, "create report with LADO questions", func(q *gen.Queries) error {
		var err error
		if row, err = insertReportTx(ctx, q, rec); err != nil {
			return err
		}
		added = added[:0]
		for _, question := range questions {
			n, err := q.InsertLadoReportQuestion(ctx, gen.InsertLadoReportQuestionParams{
				ID:        question.ID,
				ReportID:  question.ReportID,
				ProjectID: string(question.ProjectID),
				SessionID: string(question.SessionID),
				TaskID:    string(question.TaskID),
				Issue:     int64(question.Issue),
				Position:  int64(question.Position),
				Question:  question.Question,
				CreatedAt: question.CreatedAt.UTC(),
			})
			if err != nil {
				return err
			}
			if n > 0 {
				added = append(added, question)
			}
		}
		return nil
	})
	if err != nil {
		return domain.ReportRecord{}, nil, errors.Errorf("create report %s: %w", rec.ID, err)
	}
	created := reportFromGen(row)
	created.Outputs = append([]domain.ReportOutput(nil), rec.Outputs...)
	return created, added, nil
}

// ListOpenLadoReportQuestions returns the questions of a project that have
// no record in lado_ask_answers yet, oldest first.
func (s *Store) ListOpenLadoReportQuestions(ctx context.Context, project domain.ProjectID) ([]domain.LadoReportQuestion, error) {
	rows, err := s.qr.ListOpenLadoReportQuestions(ctx, string(project))
	if err != nil {
		return nil, errors.Errorf("list open LADO report questions of project %s: %w", project, err)
	}
	questions := make([]domain.LadoReportQuestion, 0, len(rows))
	for _, row := range rows {
		questions = append(questions, domain.LadoReportQuestion{
			ID:        row.ID,
			ReportID:  row.ReportID,
			ProjectID: domain.ProjectID(row.ProjectID),
			SessionID: domain.SessionID(row.SessionID),
			TaskID:    domain.LadoTaskID(row.TaskID),
			Issue:     int(row.Issue),
			Position:  int(row.Position),
			Question:  row.Question,
			CreatedAt: row.CreatedAt,
		})
	}
	return questions, nil
}

// AddLadoAskAnswerWithNotice records the answer to a report question, its
// audit event and the orchestrator notice that carries it in one
// transaction. A question that already has a record is refused with
// domain.ErrLadoReportQuestionClosed and nothing is written; a record
// Validate refuses is refused with domain.ErrLadoAskInvalid.
func (s *Store) AddLadoAskAnswerWithNotice(ctx context.Context, answer domain.LadoAskAnswer, audit domain.LadoAuditEvent, notice domain.LadoOrchestratorNotice) error {
	if err := answer.Validate(); err != nil {
		return err
	}
	if notice.Key == "" || notice.ProjectID == "" || notice.Text == "" {
		return errors.Errorf("%w: the notice needs its project, key and text", domain.ErrLadoAskInvalid)
	}
	if notice.OccurredAt.IsZero() {
		notice.OccurredAt = answer.CreatedAt
	}
	if notice.CreatedAt.IsZero() {
		notice.CreatedAt = notice.OccurredAt
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	return s.inTx(ctx, "add LADO ask answer with notice", func(q *gen.Queries) error {
		n, err := q.CountLadoAskAnswersOfKey(ctx, gen.CountLadoAskAnswersOfKeyParams{
			SessionID: string(answer.SessionID), AskKey: answer.AskKey,
		})
		if err != nil {
			return err
		}
		if n > 0 {
			return domain.ErrLadoReportQuestionClosed
		}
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
		if _, err := appendLadoAuditEventTx(ctx, q, audit); err != nil {
			return err
		}
		_, err = q.InsertLadoOrchestratorNotice(ctx, gen.InsertLadoOrchestratorNoticeParams{
			ProjectID: string(notice.ProjectID), NoticeKey: notice.Key, Text: notice.Text,
			OccurredAt: notice.OccurredAt.UTC(), CreatedAt: notice.CreatedAt.UTC(),
		})
		return err
	})
}
