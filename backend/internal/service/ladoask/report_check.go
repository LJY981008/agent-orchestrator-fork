package ladoask

// LADO fork (#192): the shape of a LADO worker's needs-input question. The
// Ask tab shows the note's first line as the question, so the report service
// refuses a needs-input report of an Ask worker in a LADO mode project whose
// first line is not one short question (domain.CheckLadoAskQuestion), or that
// has no recommendation line (#280, domain.CheckLadoAskRecommendation). The
// refusal tells the worker the right shape, and that a tool, permission or
// precondition error goes to --stuck, so it can send the report again at once.

import (
	"context"
	"fmt"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// CheckReport is the report service's CheckNote hook (reportsvc.Deps). A
// needs-input report of an Ask worker (domain.IsLadoAskWorkerClientRequestID)
// in a LADO mode project must pass domain.CheckLadoAskQuestion and
// domain.CheckLadoAskRecommendation, or it is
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
	err = domain.CheckLadoAskQuestion(note)
	if err == nil {
		err = domain.CheckLadoAskRecommendation(note)
	}
	if err != nil {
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
		case domain.LadoAskQuestionNoRecommendation:
			problem = "it has no Recommendation: line above Background:"
		}
	}
	return fmt.Sprintf("The needs-input note was not stored: %s. "+
		"Write the first line as one question for the developer, at most %d characters, ending in \"?\"; "+
		"start it with %s when the action is risky, such as a production write, sending something out, or something that cannot be undone. "+
		"On the lines below write Options: (what each choice leads to), "+
		"Recommendation: (the answer you recommend, in one line that makes sense when the developer sends it back to you as written; Recommendation: %s when you recommend none), "+
		"If no answer: and Background:, with the whole note at most %d characters. %s\n\nFor example:\n%s",
		problem, domain.LadoAskQuestionMaxFirstLine, domain.LadoAskRiskMark, domain.LadoAskRecommendationNone,
		domain.MaxReportTextCharacters, domain.LadoAskStuckSentence, domain.LadoAskNoteExample)
}
