package domain

// LADO fork: the Ask list (issue #129). The questions a LADO worker asks the
// developer, its `ao report --needs-input` notes and its chat's pending
// approval and input requests, gather in the Ask tab of the app's inspector,
// where the developer answers them. No Ask row is stored: the open questions
// are worked out from the reports, the conversation activities and messages
// and the relays at each read (service ladoask). Only what the Ask list
// itself did, an answer sent or a question moved to resolved, is stored
// (lado_ask_answers).

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// LadoAskKind is what kind of question an Ask is.
type LadoAskKind string

// Ask kinds.
const (
	// LadoAskNeedsInput is a worker's needs-input report.
	LadoAskNeedsInput LadoAskKind = "needs_input"
	// LadoAskChatApproval is a pending approval request of a worker's chat.
	LadoAskChatApproval LadoAskKind = "chat_approval"
	// LadoAskChatInput is a pending input request of a worker's chat.
	LadoAskChatInput LadoAskKind = "chat_input"
	// LadoAskReportQuestion is a question that does not block the work, added
	// to a done report with --question (#191). Its answer goes to the
	// project's orchestrator, not to the ended worker.
	LadoAskReportQuestion LadoAskKind = "report_question"
)

// Valid reports whether k is a known kind.
func (k LadoAskKind) Valid() bool {
	switch k {
	case LadoAskNeedsInput, LadoAskChatApproval, LadoAskChatInput, LadoAskReportQuestion:
		return true
	}
	return false
}

// LadoAskOutcome is how the Ask list closed a question.
type LadoAskOutcome string

// Outcomes of lado_ask_answers.
const (
	// LadoAskAnswered: the developer's answer reached the worker.
	LadoAskAnswered LadoAskOutcome = "answered"
	// LadoAskResolved: the developer moved the question to resolved without
	// sending anything, because it was answered some way LADO has no record
	// of or its worker ended.
	LadoAskResolved LadoAskOutcome = "resolved"
)

// Valid reports whether o is a known outcome.
func (o LadoAskOutcome) Valid() bool {
	return o == LadoAskAnswered || o == LadoAskResolved
}

// LadoAskClosedBy is the other way a question was answered, outside the Ask
// list.
type LadoAskClosedBy string

// Ways a question closes outside the Ask list.
const (
	// LadoAskClosedByRelay: a relay (ao lado relay) reached the worker after
	// the question.
	LadoAskClosedByRelay LadoAskClosedBy = "relay"
	// LadoAskClosedByChatMessage: the developer wrote to the worker's chat
	// after the question.
	LadoAskClosedByChatMessage LadoAskClosedBy = "chat_message"
)

// LadoAskWindow is how far back the Ask list reads reports, relays and
// records.
const LadoAskWindow = 7 * 24 * time.Hour

// LadoAskQuoteMaxRunes is how much of the question the answer sent to a worker
// quotes.
const LadoAskQuoteMaxRunes = 300

// LadoAskAnswerIDPrefix starts the id of a lado_ask_answers row:
// "lado-ask-answer-<uuid>".
const LadoAskAnswerIDPrefix = "lado-ask-answer-"

// Audit actions of the Ask list.
const (
	LadoAskAuditAnswered = "lado.ask.answered"
	LadoAskAuditResolved = "lado.ask.resolved"
)

// LadoAskAuditAction is the audit action of a record with outcome o.
func LadoAskAuditAction(o LadoAskOutcome) string {
	if o == LadoAskResolved {
		return LadoAskAuditResolved
	}
	return LadoAskAuditAnswered
}

// Error codes of the Ask API (apierr codes).
const (
	// LadoAskNotOpen: no open question of the session has that key, or it
	// closed meanwhile.
	LadoAskNotOpen = "LADO_ASK_NOT_OPEN"
	// LadoAskWorkerGone: the question's worker ended, so no answer can reach
	// it; move the question to resolved instead. The details carry the task
	// id and the issue.
	LadoAskWorkerGone = "LADO_ASK_WORKER_GONE"
	// LadoAskDeliveryFailed: the answer did not reach the worker. Nothing is
	// recorded and the question stays open.
	LadoAskDeliveryFailed = "LADO_ASK_DELIVERY_FAILED"
	// LadoAskInvalid: the request does not fit the question's kind, such as
	// an empty answer or a decision the request does not offer.
	LadoAskInvalid = "LADO_ASK_INVALID"
)

// ErrLadoAskInvalid means a record of lado_ask_answers that Validate refuses.
var ErrLadoAskInvalid = errors.New("invalid LADO ask answer")

// LadoAsk is one open question of a LADO worker.
type LadoAsk struct {
	// Key names the question within its session: LadoNeedsInputAskKey of the
	// note, LadoChatAskKey of the request or LadoReportQuestionAskKey of a
	// report question.
	Key       string
	Kind      LadoAskKind
	ProjectID ProjectID
	SessionID SessionID
	// TaskID and Issue are the worker's task, empty and 0 when LADO cannot
	// tell.
	TaskID LadoTaskID
	Issue  int
	// Question is the latest note as the worker wrote it, or the request's
	// summary.
	Question string
	// RepeatCount is how many times the worker asked it since it was last
	// closed; 1 for a chat request.
	RepeatCount  int
	FirstAskedAt time.Time
	LastAskedAt  time.Time
	// RequestID is a chat request's provider request id, empty for a note.
	RequestID string
	// Activity is a chat request's pending activity, nil for a note.
	Activity *ConversationActivity
	// Gone is set when the worker ended: the question can no longer be
	// answered, only moved to resolved.
	Gone bool
}

// LadoAskAnswer is one record of lado_ask_answers: an answer the Ask list
// delivered or a question it moved to resolved.
type LadoAskAnswer struct {
	ID        string
	ProjectID ProjectID
	SessionID SessionID
	AskKey    string
	Kind      LadoAskKind
	Outcome   LadoAskOutcome
	TaskID    LadoTaskID
	Issue     int
	// Question is the question as it stood when it closed.
	Question string
	// Answer is the text, decision or action sent; empty when resolved.
	Answer    string
	CreatedAt time.Time
}

// Validate refuses a record lado_ask_answers would not hold, wrapping
// ErrLadoAskInvalid.
func (a LadoAskAnswer) Validate() error {
	switch {
	case !strings.HasPrefix(a.ID, LadoAskAnswerIDPrefix) || len(a.ID) == len(LadoAskAnswerIDPrefix):
		return errors.Errorf("%w: id must start with %s", ErrLadoAskInvalid, LadoAskAnswerIDPrefix)
	case a.ProjectID == "" || a.SessionID == "" || a.AskKey == "":
		return errors.Errorf("%w: project, session and key are required", ErrLadoAskInvalid)
	case !a.Kind.Valid():
		return errors.Errorf("%w: unknown kind %q", ErrLadoAskInvalid, a.Kind)
	case !a.Outcome.Valid():
		return errors.Errorf("%w: unknown outcome %q", ErrLadoAskInvalid, a.Outcome)
	case a.Outcome == LadoAskResolved && a.Answer != "":
		return errors.Errorf("%w: a resolved question carries no answer", ErrLadoAskInvalid)
	case a.Outcome == LadoAskAnswered && strings.TrimSpace(a.Answer) == "":
		return errors.Errorf("%w: an answered question needs its answer", ErrLadoAskInvalid)
	case a.Issue < 0:
		return errors.Errorf("%w: issue must not be negative", ErrLadoAskInvalid)
	case a.CreatedAt.IsZero():
		return errors.Errorf("%w: time is required", ErrLadoAskInvalid)
	}
	return nil
}

// LadoAskClosedElsewhere is a question answered outside the Ask list: a relay
// or a developer chat message reached the worker after it.
type LadoAskClosedElsewhere struct {
	Key       string
	SessionID SessionID
	Question  string
	By        LadoAskClosedBy
	At        time.Time
}

// LadoAskSession is a LADO worker session the Ask list reads.
type LadoAskSession struct {
	ID              SessionID
	ProjectID       ProjectID
	DisplayName     string
	Harness         AgentHarness
	ClientRequestID string
	Activity        ActivityState
	IsTerminated    bool
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// LadoAskPendingActivity is a pending approval or input request of a LADO
// worker's chat.
type LadoAskPendingActivity struct {
	SessionID SessionID
	Activity  ConversationActivity
}

// LadoAskRelayDelivery is a relay that reached a worker.
type LadoAskRelayDelivery struct {
	SessionID   SessionID
	DeliveredAt time.Time
}

// ladoNeedsInputKeyPrefix and ladoChatKeyPrefix start the two kinds of key.
const (
	ladoNeedsInputKeyPrefix = "ni:"
	ladoChatKeyPrefix       = "chat:"
	// ladoReportQuestionKeyPrefix starts the key of a report question (#191).
	ladoReportQuestionKeyPrefix = "rq:"
)

// LadoNeedsInputAskKey is the key of a needs-input note: "ni:" and the first
// 16 hex digits of the sha256 of the note with its runs of white space folded
// into one space and its ends trimmed. Notes that differ only in white space
// are the same question.
func LadoNeedsInputAskKey(note string) string {
	sum := sha256.Sum256([]byte(strings.Join(strings.Fields(note), " ")))
	return ladoNeedsInputKeyPrefix + hex.EncodeToString(sum[:])[:16]
}

// LadoChatAskKey is the key of a chat request: "chat:<request id>".
func LadoChatAskKey(requestID string) string {
	return ladoChatKeyPrefix + requestID
}

// LadoReportQuestionAskKey is the key of a report question: "rq:<question
// id>" (#191).
func LadoReportQuestionAskKey(questionID string) string {
	return ladoReportQuestionKeyPrefix + questionID
}

// IsLadoReportQuestionAskKey reports whether key names a report question.
func IsLadoReportQuestionAskKey(key string) bool {
	return strings.HasPrefix(key, ladoReportQuestionKeyPrefix) && len(key) > len(ladoReportQuestionKeyPrefix)
}

// IsLadoAskWorkerClientRequestID reports whether a session with client
// request id id is a worker whose questions go to the Ask list: an execution
// worker, a parts run's part, merge or integration worker. A gardener, a
// self-watch analyst (any id under "lado:selfwatch/"), a plan worker (its
// questions become the plan's open questions) and a resolve worker
// (ladoqueue ends its needs-input in a needs_human alarm) are not.
func IsLadoAskWorkerClientRequestID(id string) bool {
	if IsLadoGardenerClientRequestID(id) || IsLadoPlanWorkerClientRequestID(id) || strings.HasPrefix(id, ladoSelfClientRequestPrefix) {
		return false
	}
	if _, _, ok := ParseLadoClientRequestID(id); ok {
		return true
	}
	r, ok := ParseLadoRunClientRequestID(id)
	return ok && !r.Resolve()
}

// The answer the Ask list sends a worker, in Korean for ko and in English for
// any other language. The question is quoted so the worker knows which one is
// answered.
const (
	ladoAskAnswerHead   = "개발자가 LADO Ask 목록에서 질문에 답했습니다."
	ladoAskAnswerHeadEn = "The developer answered your question in the LADO Ask list."
	ladoAskQuestion     = "질문:"
	ladoAskQuestionEn   = "Question:"
	ladoAskAnswer       = "답:"
	ladoAskAnswerEn     = "Answer:"
)

// LadoAskAnswerHeads are the head lines LadoAskAnswerTextIn starts with, one
// per language. A developer message that starts with one is an answer the Ask
// list sent itself: it closes only the question its record names, never the
// worker's other questions as "answered some other way".
func LadoAskAnswerHeads() []string {
	return []string{ladoAskAnswerHead, ladoAskAnswerHeadEn}
}

// LadoAskAnswerTextIn is the message an answer sends to the worker: a head
// line, the first LadoAskQuoteMaxRunes characters of the question as a quote
// and the answer.
func LadoAskAnswerTextIn(lang LadoResponseLanguage, question, answer string) string {
	quote := strings.TrimSpace(question)
	if utf8.RuneCountInString(quote) > LadoAskQuoteMaxRunes {
		quote = strings.TrimSpace(string([]rune(quote)[:LadoAskQuoteMaxRunes])) + "…"
	}
	lines := strings.Split(quote, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight("> "+line, " ")
	}
	var b strings.Builder
	b.WriteString(ladoNoticeText(lang, ladoAskAnswerHead, ladoAskAnswerHeadEn))
	b.WriteString("\n\n")
	b.WriteString(ladoNoticeText(lang, ladoAskQuestion, ladoAskQuestionEn))
	b.WriteString("\n")
	b.WriteString(strings.Join(lines, "\n"))
	b.WriteString("\n\n")
	b.WriteString(ladoNoticeText(lang, ladoAskAnswer, ladoAskAnswerEn))
	b.WriteString("\n")
	b.WriteString(strings.TrimSpace(answer))
	return b.String()
}

// The one line the orchestrator gets for a worker question instead of its
// note. It never carries the question.
const (
	ladoNoticeAsk          = "#%d 워커 질문 — 앱 Ask 탭에서 답한다"
	ladoNoticeAskEn        = "#%d worker question — answer it in the app's Ask tab"
	ladoNoticeAskNoIssue   = "워커 질문 — 앱 Ask 탭에서 답한다"
	ladoNoticeAskNoIssueEn = "worker question — answer it in the app's Ask tab"
)

// LadoNoticeAskIn is the notice line for a worker question of task issue, or
// without a number when issue is 0. It is in Korean for ko and in English for
// any other lang (#116).
func LadoNoticeAskIn(lang LadoResponseLanguage, issue int) string {
	if issue <= 0 {
		return ladoNoticeLine("%s", ladoNoticeText(lang, ladoNoticeAskNoIssue, ladoNoticeAskNoIssueEn))
	}
	return ladoNoticeLine(ladoNoticeText(lang, ladoNoticeAsk, ladoNoticeAskEn), issue)
}
