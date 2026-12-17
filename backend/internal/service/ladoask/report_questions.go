package ladoask

// LADO fork (#191): questions that do not block the work. A LADO worker adds
// them to its done report; the report is stored and settled like any done
// report, so the run goes on. The questions are listed under NonBlocking
// until the developer answers or resolves them, also after the worker ended:
// an ended worker is what is expected, so they are never Gone. An answer is
// not sent to the worker; it is recorded with a LADO notice for the
// project's orchestrator in one transaction.

import (
	"context"
	stderrors "errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// CreateReportWithQuestions is the report service's question hook
// (reportsvc.ReportQuestions): it stores a done report of a LADO worker with
// its questions in one transaction. A session that is not a LADO worker
// whose questions go to the Ask list (domain.IsLadoReportQuestionClientRequestID),
// or one of a project without LADO mode, is refused with
// domain.LadoReportQuestionUnsupported and nothing is stored.
func (s *Service) CreateReportWithQuestions(ctx context.Context, session domain.SessionRecord, rec domain.ReportRecord, questions []string) (domain.ReportRecord, error) {
	if session.Kind != domain.KindWorker || !domain.IsLadoReportQuestionClientRequestID(session.ClientRequestID) {
		return domain.ReportRecord{}, unsupportedReportQuestions()
	}
	project := rec.ProjectID
	if project == "" {
		project = session.ProjectID
	}
	settings, err := s.deps.Store.LadoProjectSettings(ctx, project)
	if err != nil {
		return domain.ReportRecord{}, errors.Errorf("read the LADO settings of project %s: %w", project, err)
	}
	if !settings.LadoMode {
		return domain.ReportRecord{}, unsupportedReportQuestions()
	}
	task, issue, err := s.taskOf(ctx, taskCache{}, session.ID, session.ClientRequestID)
	if err != nil {
		return domain.ReportRecord{}, err
	}
	rows := make([]domain.LadoReportQuestion, len(questions))
	for i, q := range questions {
		rows[i] = domain.LadoReportQuestion{
			ID:        domain.LadoReportQuestionIDPrefix + s.deps.NewID(),
			ProjectID: project, SessionID: session.ID, TaskID: task, Issue: issue,
			Position: i, Question: q, CreatedAt: rec.CreatedAt,
		}
	}
	created, _, err := s.deps.Store.CreateReportWithLadoQuestions(ctx, rec, rows)
	if err != nil {
		return domain.ReportRecord{}, err
	}
	return created, nil
}

func unsupportedReportQuestions() error {
	return apierr.Invalid(domain.LadoReportQuestionUnsupported,
		"Only LADO workers of a project with LADO mode on can add questions to a done report.", nil)
}

// reportQuestionAsks lists a project's open report questions as asks, oldest
// first.
func (s *Service) reportQuestionAsks(ctx context.Context, project domain.ProjectID) ([]domain.LadoAsk, error) {
	questions, err := s.deps.Store.ListOpenLadoReportQuestions(ctx, project)
	if err != nil {
		return nil, errors.Errorf("list the LADO report questions of project %s: %w", project, err)
	}
	asks := make([]domain.LadoAsk, 0, len(questions))
	for _, q := range questions {
		asks = append(asks, domain.LadoAsk{
			Key: domain.LadoReportQuestionAskKey(q.ID), Kind: domain.LadoAskReportQuestion,
			ProjectID: q.ProjectID, SessionID: q.SessionID, TaskID: q.TaskID, Issue: q.Issue,
			Question: q.Question, RepeatCount: 1, FirstAskedAt: q.CreatedAt, LastAskedAt: q.CreatedAt,
		})
	}
	return asks, nil
}

// answerReportQuestion records the developer's answer to a report question
// with the orchestrator's notice. Nothing goes to the worker. A question that
// got a record meanwhile is LadoAskNotOpen and no notice is queued.
func (s *Service) answerReportQuestion(ctx context.Context, ask domain.LadoAsk, in AnswerInput) error {
	text := strings.TrimSpace(in.Text)
	if text == "" || utf8.RuneCountInString(text) > AnswerTextMaxRunes {
		return apierr.Invalid(domain.LadoAskInvalid,
			fmt.Sprintf("The answer must be 1 to %d characters.", AnswerTextMaxRunes), nil)
	}
	rec, event, err := s.newRecord(ask, domain.LadoAskAnswered, text, in)
	if err != nil {
		return err
	}
	notice := domain.LadoOrchestratorNotice{
		ProjectID: ask.ProjectID,
		Key:       domain.LadoAskAnswerNoticeKey(rec.ID),
		Text: domain.LadoNoticeReportQuestionAnswerIn(s.language(ctx), ask.Issue, ask.TaskID, ask.SessionID,
			ask.Question, text),
		OccurredAt: rec.CreatedAt,
		CreatedAt:  rec.CreatedAt,
	}
	if err := s.deps.Store.AddLadoAskAnswerWithNotice(ctx, rec, event, notice); err != nil {
		if stderrors.Is(err, domain.ErrLadoReportQuestionClosed) {
			return notOpen(ask.SessionID, ask.Key)
		}
		return errors.Errorf("record the LADO ask %s of session %s: %w", ask.Key, ask.SessionID, err)
	}
	return nil
}
