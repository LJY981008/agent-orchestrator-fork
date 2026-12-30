package controllers

// LADO fork: DTOs of the Ask list (issue #129,
// docs/LJY-PRD/adr/0019-ask-list.md). Times are RFC 3339 in UTC.

import "time"

// LadoAskListResponse is a project's Ask list.
type LadoAskListResponse struct {
	ProjectID string `json:"projectId"`
	LadoMode  bool   `json:"ladoMode" description:"False for a project without LADO mode; its list is empty."`
	// Workers are the project's LADO workers whose questions the list
	// gathers, oldest first.
	Workers []LadoAskWorkerResponse `json:"workers" description:"The project's LADO execution, part, merge and integration workers seen in the last seven days, oldest first."`
	Open    []LadoAskResponse       `json:"open" description:"The questions the developer can answer, oldest first."`
	Gone    []LadoAskResponse       `json:"gone" description:"The open questions of workers that ended, oldest first: they take no answer, only a move to resolved."`
	// NonBlocking are the questions workers added to their done reports
	// (#191).
	NonBlocking []LadoAskResponse       `json:"nonBlocking" description:"The questions LADO workers added to their done reports, oldest first: the work went on, they wait for an answer, which goes to the project's orchestrator, or a move to resolved. They are never gone."`
	Resolved    []LadoAskClosedResponse `json:"resolved" description:"The Ask list's recent answers and resolves and the questions answered by a relay or a developer chat message in the last seven days, newest first."`
}

// LadoAskWorkerResponse is one LADO worker of a project's Ask list.
type LadoAskWorkerResponse struct {
	SessionID    string    `json:"sessionId"`
	DisplayName  string    `json:"displayName"`
	Harness      string    `json:"harness"`
	Activity     string    `json:"activity" description:"The session's activity state."`
	IsTerminated bool      `json:"isTerminated"`
	Live         bool      `json:"live" description:"False once the session ended or its agent exited; its open questions are then gone."`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
	TaskID       string    `json:"taskId" description:"The worker's LADO task; empty when LADO cannot tell."`
	Issue        int       `json:"issue" description:"The task's issue number; 0 when there is none."`
}

// LadoAskResponse is one open question of a LADO worker.
type LadoAskResponse struct {
	Key       string `json:"key" description:"Names the question within its session: ni:<hash> for a needs-input note, chat:<requestId> for a chat request, rq:<question id> for a question of a done report."`
	Kind      string `json:"kind" enum:"needs_input,chat_approval,chat_input,report_question"`
	ProjectID string `json:"projectId"`
	SessionID string `json:"sessionId"`
	TaskID    string `json:"taskId"`
	Issue     int    `json:"issue"`
	Question  string `json:"question" description:"The latest note as the worker wrote it, or the chat request's summary."`
	// Recommendation is read from the note at each read (#280).
	Recommendation string    `json:"recommendation,omitempty" description:"The answer the needs_input note's or report question's recommendation line offers, sent as written when the developer takes it; omitted when there is none, the line says none, or the kind is a chat request."`
	RepeatCount    int       `json:"repeatCount" description:"How many times the worker asked it since it was last closed; 1 for a chat request."`
	FirstAskedAt   time.Time `json:"firstAskedAt"`
	LastAskedAt    time.Time `json:"lastAskedAt"`
	RequestID      string    `json:"requestId,omitempty" description:"A chat request's provider request id."`
	// Activity is a chat request's pending activity, as the conversation
	// routes carry it.
	Activity *ConversationActivityResponse `json:"activity,omitempty" description:"A chat request's pending approval or input activity, the shape the conversation timeline uses."`
	Gone     bool                          `json:"gone" description:"The worker ended: the question takes no answer, only a move to resolved."`
}

// LadoAskClosedResponse is a question of the Resolved section.
type LadoAskClosedResponse struct {
	SessionID string    `json:"sessionId"`
	Key       string    `json:"key"`
	Kind      string    `json:"kind,omitempty" enum:"needs_input,chat_approval,chat_input,report_question"`
	TaskID    string    `json:"taskId"`
	Issue     int       `json:"issue"`
	Question  string    `json:"question"`
	Outcome   string    `json:"outcome,omitempty" enum:"answered,resolved" description:"How the Ask list closed it; omitted when it closed some other way."`
	Answer    string    `json:"answer,omitempty" description:"The answer the Ask list sent; omitted for a resolve."`
	By        string    `json:"by,omitempty" enum:"relay,chat_message" description:"How it closed outside the Ask list; omitted for an Ask list record."`
	At        time.Time `json:"at"`
}

// LadoAskCountsResponse is the number of open questions of every LADO mode
// project.
type LadoAskCountsResponse struct {
	Projects []LadoAskProjectCountResponse `json:"projects"`
}

// LadoAskProjectCountResponse is one LADO mode project's number of open
// questions.
type LadoAskProjectCountResponse struct {
	ProjectID string `json:"projectId"`
	Open      int    `json:"open" description:"Open questions, those of ended workers included until they are moved to resolved."`
	// NonBlocking is counted apart from Open (#191).
	NonBlocking int `json:"nonBlocking" description:"Questions of done reports waiting for an answer, apart from open: the work does not wait for them."`
}

// AnswerLadoAskRequest answers one open question. The field that answers
// depends on its kind: text for needs_input, decisionId for chat_approval,
// action (and content with accept) for chat_input.
type AnswerLadoAskRequest struct {
	ProjectID  string         `json:"projectId"`
	SessionID  string         `json:"sessionId"`
	Key        string         `json:"key"`
	Text       string         `json:"text,omitempty" description:"A needs_input or report_question answer, 1 to 4000 characters. A needs_input answer reaches the worker as a message the developer wrote; a report_question answer goes to the project's orchestrator as a LADO notice and the worker is not woken."`
	DecisionID string         `json:"decisionId,omitempty" description:"A chat approval's answer: one of the decisions its activity offers."`
	Action     string         `json:"action,omitempty" enum:"accept,decline,cancel" description:"A chat input request's answer."`
	Content    map[string]any `json:"content,omitempty" description:"The form content of a chat input request answered with accept."`
}

// ResolveLadoAskRequest moves an open question to resolved without sending
// anything.
type ResolveLadoAskRequest struct {
	ProjectID string `json:"projectId"`
	SessionID string `json:"sessionId"`
	Key       string `json:"key"`
}
