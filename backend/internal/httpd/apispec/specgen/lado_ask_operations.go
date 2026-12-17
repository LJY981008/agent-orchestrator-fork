package specgen

// LADO fork: the Ask list routes (issue #129,
// docs/LJY-PRD/adr/0019-ask-list.md). Their schema names join schemaNames
// here, as lado_operations.go does.

import (
	"net/http"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
)

func init() {
	for defaultName, clean := range ladoAskSchemaNames {
		schemaNames[defaultName] = clean
	}
}

var ladoAskSchemaNames = map[string]string{
	"ControllersLadoAskListResponse":         "LadoAskListResponse",
	"ControllersLadoAskWorkerResponse":       "LadoAskWorkerResponse",
	"ControllersLadoAskResponse":             "LadoAskResponse",
	"ControllersLadoAskClosedResponse":       "LadoAskClosedResponse",
	"ControllersLadoAskCountsResponse":       "LadoAskCountsResponse",
	"ControllersLadoAskProjectCountResponse": "LadoAskProjectCountResponse",
	"ControllersAnswerLadoAskRequest":        "AnswerLadoAskRequest",
	"ControllersResolveLadoAskRequest":       "ResolveLadoAskRequest",
}

// ladoAskOperations are the Ask list routes. Answering and resolving answer
// with the project's list afterwards.
func ladoAskOperations() []operation {
	projectID := []any{controllers.LadoProjectIDParam{}}
	list := controllers.LadoAskListResponse{}
	return []operation{
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/asks", id: "listLadoProjectAsks", tag: "lado",
			summary:    "List a LADO mode project's Ask list: its LADO workers, the open questions of their needs-input reports and pending chat requests, those of workers that ended, the questions done reports attached without blocking the work (nonBlocking), and the recently closed ones; a project without LADO mode answers an empty list",
			pathParams: projectID,
			resps:      ladoResps(http.StatusOK, list),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/asks/counts", id: "getLadoAskCounts", tag: "lado",
			summary: "Count the open questions of every LADO mode project, those of ended workers included until they are moved to resolved",
			resps:   ladoResps(http.StatusOK, controllers.LadoAskCountsResponse{}),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/asks/answer", id: "answerLadoAsk", tag: "lado",
			summary: "Answer an open question: a needs-input answer reaches the worker as a message the developer wrote, a chat request is resolved with the decision or form; recorded only once delivered. A report_question (a question a LADO worker attached to its done report without blocking the work) is not sent to the worker: the answer is recorded with one LADO notice to the project orchestrator. 404 LADO_ASK_NOT_OPEN, 409 LADO_ASK_WORKER_GONE, 400 LADO_ASK_INVALID, 502 LADO_ASK_DELIVERY_FAILED (the question stays open)",
			reqBody: controllers.AnswerLadoAskRequest{},
			resps:   ladoResps(http.StatusOK, list, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusBadGateway),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/asks/resolve", id: "resolveLadoAsk", tag: "lado",
			summary: "Move an open needs-input question, or any question of an ended worker, to resolved without sending anything, with a record; a report_question can be moved even while its worker lives, without a notice; a pending chat request of a live worker is refused with LADO_ASK_INVALID",
			reqBody: controllers.ResolveLadoAskRequest{},
			resps:   ladoResps(http.StatusOK, list, http.StatusBadRequest, http.StatusNotFound),
		},
	}
}
