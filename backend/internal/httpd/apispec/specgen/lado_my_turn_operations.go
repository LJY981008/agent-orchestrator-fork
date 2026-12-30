package specgen

// LADO fork: the "my turn" list and the decision metrics routes (issue
// #280). Their schema names join schemaNames here, as
// lado_bundle_operations.go does.

import (
	"net/http"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
)

func init() {
	for defaultName, clean := range ladoMyTurnSchemaNames {
		schemaNames[defaultName] = clean
	}
}

var ladoMyTurnSchemaNames = map[string]string{
	"ControllersLadoTaskTurnResponse":               "LadoTaskTurnResponse",
	"ControllersLadoMyTurnResponse":                 "LadoMyTurnResponse",
	"ControllersLadoMyTurnItem":                     "LadoMyTurnItem",
	"ControllersLadoMyTurnProjectResponse":          "LadoMyTurnProjectResponse",
	"ControllersLadoMyTurnHandledRequest":           "LadoMyTurnHandledRequest",
	"ControllersLadoDecisionMetricsQuery":           "LadoDecisionMetricsQuery",
	"ControllersLadoDecisionMetricsResponse":        "LadoDecisionMetricsResponse",
	"ControllersLadoDecisionMetricsDecisions":       "LadoDecisionMetricsDecisions",
	"ControllersLadoDecisionMetricsWait":            "LadoDecisionMetricsWait",
	"ControllersLadoDecisionMetricsProjectSwitches": "LadoDecisionMetricsProjectSwitches",
	"ControllersLadoDecisionMetricsStatusMessages":  "LadoDecisionMetricsStatusMessages",
}

// ladoMyTurnOperations are the "my turn" list, its handled records and the
// decision metrics. None takes X-LADO-Presence: a handled record is only
// measured and never read as an approval.
func ladoMyTurnOperations() []operation {
	return []operation{
		{
			method: http.MethodGet, path: "/api/v1/lado/my-turn", id: "getLadoMyTurn", tag: "lado",
			summary: "List every decision the developer owes across the LADO mode projects: plan approvals and bundles, integration approvals, merges, database changes, worker questions and tasks that need a look, blocking ones first and the longest waiting first. A project that cannot be read goes to failedProjects and the others still list",
			resps:   ladoResps(http.StatusOK, controllers.LadoMyTurnResponse{}),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/my-turn/handled", id: "recordLadoMyTurnHandled", tag: "lado",
			summary: "Record that a decision was made from the My turn list, for the decision metrics only. The daemon finds the decision record by ref and writes one my_turn.handled audit event per record, once; 400 LADO_MY_TURN_INVALID for another kind, a project without LADO mode or a ref or sessionId over 200 bytes, 404 LADO_MY_TURN_NOT_FOUND when no such decision is in the project. Neither writes anything",
			reqBody: controllers.LadoMyTurnHandledRequest{},
			resps:   ladoResps(http.StatusNoContent, nil, http.StatusBadRequest, http.StatusNotFound),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/decision-metrics", id: "getLadoDecisionMetrics", tag: "lado",
			summary:    "Measure the developer's decisions over [from, to) from the existing records: decisions per day, waits per kind, project switches with and without those handled in the My turn list, and status questions. Computed at read time, days split at the daemon's local midnight; 400 INVALID_QUERY when from or to is missing or from is later than to",
			pathParams: []any{controllers.LadoDecisionMetricsQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoDecisionMetricsResponse{}, http.StatusBadRequest),
		},
	}
}
