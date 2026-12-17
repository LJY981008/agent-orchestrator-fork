package report

// LADO fork (#191): a worker's done report may carry questions that do not
// block the work. The report is stored and settled exactly like a done report
// without questions; LADO keeps the questions beside it for the Ask tab, and
// the developer's answer goes to the project orchestrator, not the worker.

import (
	"context"
	"fmt"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// ReportQuestions stores a done report together with its non-blocking
// questions in one transaction. LADO implements it; without it reports
// carrying questions are refused.
type ReportQuestions interface {
	CreateReportWithQuestions(ctx context.Context, session domain.SessionRecord, rec domain.ReportRecord, questions []string) (domain.ReportRecord, error)
}

// createReport persists rec. A report without questions takes the unchanged
// store path; one with questions must be a done report and goes through the
// LADO hook so the report and its questions land together.
func (s *Service) createReport(ctx context.Context, session domain.SessionRecord, rec domain.ReportRecord, questions []string) (domain.ReportRecord, error) {
	if len(questions) == 0 {
		return s.store.CreateReport(ctx, rec)
	}
	if rec.State != domain.ReportDone || s.questions == nil {
		return domain.ReportRecord{}, invalidReportQuestions("Questions can only be attached to a done report")
	}
	if _, err := domain.ValidateLadoReportQuestions(questions); err != nil {
		return domain.ReportRecord{}, invalidReportQuestions(fmt.Sprintf(
			"Attach 1 to %d questions of at most %d characters each, none blank",
			domain.LadoReportQuestionsMax, domain.LadoReportQuestionMaxRunes))
	}
	return s.questions.CreateReportWithQuestions(ctx, session, rec, questions)
}

func invalidReportQuestions(message string) error {
	return apierr.Invalid(domain.InvalidReportQuestions, message, nil)
}
