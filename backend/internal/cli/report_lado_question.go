package cli

import (
	"errors"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// validateReportQuestions checks the --question flags of ao report before any
// request (LADO fork, #191): a question that does not block the work goes
// only on a done report, at most domain.LadoReportQuestionsMax of them, each
// non-blank and at most domain.LadoReportQuestionMaxRunes characters. The
// daemon checks the same and also that the session is a LADO worker.
func validateReportQuestions(state domain.ReportState, questions []string) error {
	if len(questions) == 0 {
		return nil
	}
	if state != domain.ReportDone {
		return usageError{errors.New("usage: --question requires --done; a question that blocks the work is a --needs-input report")}
	}
	if _, err := domain.ValidateLadoReportQuestions(questions); err != nil {
		return usageError{errors.New("usage: --question: " + err.Error())}
	}
	return nil
}
