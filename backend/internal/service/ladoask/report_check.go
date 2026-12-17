package ladoask

// LADO fork (#192): the shape of a LADO worker's needs-input question. The
// Ask tab shows the note's first line as the question, so the report service
// refuses a needs-input report of an Ask worker in a LADO mode project whose
// first line is not one short question (domain.CheckLadoAskQuestion). The
// refusal tells the worker the right shape, and that a tool, permission or
// precondition error goes to --stuck, so it can send the report again at once.

import (
	"context"
	"fmt"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// ladoAskStuckSentence ends every refusal: a system problem is not a
// question for the developer.
const ladoAskStuckSentence = "A tool, permission or precondition error is not a question for the developer: report it with `ao report --stuck`."

// CheckReport is the report service's CheckNote hook (reportsvc.Deps). A
// needs-input report of an Ask worker (domain.IsLadoAskWorkerClientRequestID)
// in a LADO mode project must pass domain.CheckLadoAskQuestion, or it is
// refused with a 400 domain.LadoAskQuestionFormatCode whose message names the
// problem and the right shape. Any other report passes, and so does one the
// project settings cannot be read for: a question is not lost to a store
// failure.
func (s *Service) CheckReport(ctx context.Context, session domain.SessionRecord, state domain.ReportState, note string) error {
	if state != domain.ReportNeedsInput || session.Kind != domain.KindWorker ||
		!domain.IsLadoAskWorkerClientRequestID(session.ClientRequestID) {
		return nil
	}
	settings, err := s.deps.Store.LadoProjectSettings(ctx, session.ProjectID)
	if err != nil {
		s.deps.Log.Warn("LADO ask: read the project settings to check a needs-input question",
			"session", session.ID, "project", session.ProjectID, "err", err)
		return nil
	}
	if !settings.LadoMode {
		return nil
	}
	if err := domain.CheckLadoAskQuestion(note); err != nil {
		return apierr.Invalid(domain.LadoAskQuestionFormatCode, ladoAskQuestionRefusal(err), nil)
	}
	return nil
}

// ladoAskQuestionRefusal is the message of a refused question, in English
// because the worker reads it.
func ladoAskQuestionRefusal(err error) string {
	problem := "its first line is not a question"
	var typed *domain.LadoAskQuestionError
	if errors.As(err, &typed) {
		switch typed.Problem {
		case domain.LadoAskQuestionEmpty:
			problem = "its first line is empty"
		case domain.LadoAskQuestionTooLong:
			problem = fmt.Sprintf("its first line is %d characters, more than %d", typed.Length, domain.LadoAskQuestionMaxFirstLine)
		case domain.LadoAskQuestionNotQuestion:
			problem = `its first line does not end in "?"`
		}
	}
	return fmt.Sprintf("The needs-input note was not stored: %s. "+
		"Write the first line as one question for the developer, at most %d characters, ending in \"?\"; "+
		"start it with [risk] when the action is risky, such as a production write, sending something out, or something that cannot be undone. "+
		"On the lines below write Options: (what each choice leads to), Recommendation:, If no answer: and Background:, "+
		"with the whole note at most %d characters. %s",
		problem, domain.LadoAskQuestionMaxFirstLine, domain.MaxReportTextCharacters, ladoAskStuckSentence)
}
