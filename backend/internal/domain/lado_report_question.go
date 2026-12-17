package domain

// LADO fork: questions that do not block the work (issue #191). A LADO worker
// adds them to its done report with `ao report --done --question "..."`. The
// report is a done report like any other, so the run goes on; the questions
// stay in lado_report_questions and show in the Ask tab under "waiting for an
// answer (work done)". The developer's answer does not go to the ended worker
// but to the project's orchestrator as a LADO notice.

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// Limits of the questions of one report.
const (
	// LadoReportQuestionsMax is how many questions one done report carries.
	LadoReportQuestionsMax = 5
	// LadoReportQuestionMaxRunes caps one question, as long as a report note
	// may be.
	LadoReportQuestionMaxRunes = 1000
)

// LadoReportQuestionIDPrefix starts the id of a lado_report_questions row:
// "lado-report-question-<uuid>".
const LadoReportQuestionIDPrefix = "lado-report-question-"

// Error codes of report questions (apierr codes).
const (
	// InvalidReportQuestions: the report's questions are not allowed: the
	// report is not done, or there are too many, or one is empty or too long.
	InvalidReportQuestions = "INVALID_REPORT_QUESTIONS"
	// LadoReportQuestionUnsupported: the reporting session is not a LADO
	// worker whose questions go to the Ask list.
	LadoReportQuestionUnsupported = "LADO_REPORT_QUESTION_UNSUPPORTED"
)

// ErrLadoReportQuestionsInvalid means questions ValidateLadoReportQuestions
// refuses.
var ErrLadoReportQuestionsInvalid = errors.New("invalid report questions")

// LadoReportQuestion is one question that does not block the work, as a LADO
// worker added it to its done report.
type LadoReportQuestion struct {
	ID        string
	ReportID  string
	ProjectID ProjectID
	SessionID SessionID
	// TaskID and Issue are the worker's task, empty and 0 when LADO cannot
	// tell.
	TaskID LadoTaskID
	Issue  int
	// Position is the question's place in its report, from 0.
	Position int
	// Question is the text exactly as the worker wrote it.
	Question  string
	CreatedAt time.Time
}

// ValidateLadoReportQuestions checks the questions of one report: 1 to
// LadoReportQuestionsMax of them, each with some text that is not white space
// and at most LadoReportQuestionMaxRunes characters. It returns them as they
// are, without trimming or folding white space. An error wraps
// ErrLadoReportQuestionsInvalid.
func ValidateLadoReportQuestions(questions []string) ([]string, error) {
	switch {
	case len(questions) == 0:
		return nil, errors.Errorf("%w: no question", ErrLadoReportQuestionsInvalid)
	case len(questions) > LadoReportQuestionsMax:
		return nil, errors.Errorf("%w: at most %d questions per report, got %d", ErrLadoReportQuestionsInvalid, LadoReportQuestionsMax, len(questions))
	}
	out := make([]string, len(questions))
	for i, q := range questions {
		if strings.TrimSpace(q) == "" {
			return nil, errors.Errorf("%w: question %d is empty", ErrLadoReportQuestionsInvalid, i+1)
		}
		if n := utf8.RuneCountInString(q); n > LadoReportQuestionMaxRunes {
			return nil, errors.Errorf("%w: question %d has %d characters, at most %d", ErrLadoReportQuestionsInvalid, i+1, n, LadoReportQuestionMaxRunes)
		}
		out[i] = q
	}
	return out, nil
}

// IsLadoReportQuestionClientRequestID reports whether a session with client
// request id id may add questions to its done report: a worker whose
// questions go to the Ask list (IsLadoAskWorkerClientRequestID) or a resolve
// worker. A gardener, a self-watch analyst and a plan worker may not.
func IsLadoReportQuestionClientRequestID(id string) bool {
	if IsLadoAskWorkerClientRequestID(id) {
		return true
	}
	r, ok := ParseLadoRunClientRequestID(id)
	return ok && r.Resolve()
}

// The notice the orchestrator gets when the developer answers a question that
// did not block the work: one notice line, then the question and the answer
// quoted line by line so no line of them reads as another LADO notice.
const (
	ladoNoticeReportQuestionAnswer          = "#%d 워커의 막지 않는 질문에 개발자가 답했습니다 — 작업 %s, 워커 %s(끝남, 깨우지 않음)"
	ladoNoticeReportQuestionAnswerEn        = "the developer answered a non-blocking question of the #%d worker — task %s, worker %s (ended, do not wake it)"
	ladoNoticeReportQuestionAnswerNoIssue   = "워커의 막지 않는 질문에 개발자가 답했습니다 — 작업 %s, 워커 %s(끝남, 깨우지 않음)"
	ladoNoticeReportQuestionAnswerNoIssueEn = "the developer answered a non-blocking worker question — task %s, worker %s (ended, do not wake it)"
)

// LadoNoticeReportQuestionAnswerIn is the notice of an answer to a report
// question, in Korean for ko and in English for any other lang. Its first line
// is a notice line (LadoNoticePrefix, at most LadoNoticeMaxRunes, no line
// break); the lines below carry the question and the answer as they were
// written, each line quoted with "> ".
func LadoNoticeReportQuestionAnswerIn(lang LadoResponseLanguage, issue int, task LadoTaskID, session SessionID, question, answer string) string {
	taskText := string(task)
	if taskText == "" {
		taskText = "-"
	}
	var head string
	if issue > 0 {
		head = ladoNoticeLine(ladoNoticeText(lang, ladoNoticeReportQuestionAnswer, ladoNoticeReportQuestionAnswerEn), issue, taskText, session)
	} else {
		head = ladoNoticeLine(ladoNoticeText(lang, ladoNoticeReportQuestionAnswerNoIssue, ladoNoticeReportQuestionAnswerNoIssueEn), taskText, session)
	}
	var b strings.Builder
	b.WriteString(head)
	b.WriteString("\n")
	b.WriteString(ladoNoticeText(lang, ladoAskQuestion, ladoAskQuestionEn))
	b.WriteString("\n")
	b.WriteString(ladoQuoteLines(question))
	b.WriteString("\n")
	b.WriteString(ladoNoticeText(lang, ladoAskAnswer, ladoAskAnswerEn))
	b.WriteString("\n")
	b.WriteString(ladoQuoteLines(answer))
	return b.String()
}

// ladoQuoteLines puts "> " before every line of s.
func ladoQuoteLines(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i, line := range lines {
		lines[i] = "> " + line
	}
	return strings.Join(lines, "\n")
}

// LadoAskAnswerNoticeKey is the key of the orchestrator notice an answer to a
// report question adds: "lado-ask-answer:<answer id>".
func LadoAskAnswerNoticeKey(answerID string) string {
	return fmt.Sprintf("lado-ask-answer:%s", answerID)
}

// ErrLadoReportQuestionClosed means the report question already has a record:
// it was answered or moved to resolved.
var ErrLadoReportQuestionClosed = errors.New("LADO report question already closed")

// Validate refuses a question lado_report_questions would not hold, wrapping
// ErrLadoReportQuestionsInvalid.
func (q LadoReportQuestion) Validate() error {
	switch {
	case !strings.HasPrefix(q.ID, LadoReportQuestionIDPrefix) || len(q.ID) == len(LadoReportQuestionIDPrefix):
		return errors.Errorf("%w: id must start with %s", ErrLadoReportQuestionsInvalid, LadoReportQuestionIDPrefix)
	case q.ReportID == "" || q.ProjectID == "" || q.SessionID == "":
		return errors.Errorf("%w: report, project and session are required", ErrLadoReportQuestionsInvalid)
	case strings.TrimSpace(q.Question) == "":
		return errors.Errorf("%w: question is empty", ErrLadoReportQuestionsInvalid)
	case q.Issue < 0 || q.Position < 0:
		return errors.Errorf("%w: issue and position must not be negative", ErrLadoReportQuestionsInvalid)
	case q.CreatedAt.IsZero():
		return errors.Errorf("%w: time is required", ErrLadoReportQuestionsInvalid)
	}
	return nil
}
