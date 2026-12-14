package specgen

// LADO fork: the routes of how an automation runs in a project in LADO mode,
// its access and extra allowances (issue #135), and its run reports (#164). Their schema names join
// schemaNames here, as lado_knowledge_operations.go does.

import (
	"net/http"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
)

func init() {
	for defaultName, clean := range ladoAutomationSchemaNames {
		schemaNames[defaultName] = clean
	}
}

var ladoAutomationSchemaNames = map[string]string{
	"ControllersLadoAutomationAllowanceBody":           "LadoAutomationAllowanceBody",
	"ControllersLadoAutomationAccessResponse":          "LadoAutomationAccessResponse",
	"ControllersUpdateLadoAutomationAccessRequest":     "UpdateLadoAutomationAccessRequest",
	"ControllersUpdateLadoAutomationAllowancesRequest": "UpdateLadoAutomationAllowancesRequest",
	"ControllersLadoAutomationRunReportBody":           "LadoAutomationRunReportBody",
	"ControllersLadoAutomationRunReportsResponse":      "LadoAutomationRunReportsResponse",
}

// ladoAutomationOperations are the automation settings routes. Changing the
// extra allowances takes X-LADO-Presence.
func ladoAutomationOperations() []operation {
	automationID := []any{controllers.AutomationIDParam{}}
	return []operation{
		{
			method: http.MethodGet, path: "/api/v1/lado/automations/{automationId}/access", id: "getLadoAutomationAccess", tag: "lado",
			summary:    "Get how an automation runs in a project in LADO mode: its access (read_only by default) and the extra allowances of its read-only sessions (none by default)",
			pathParams: automationID,
			resps:      ladoResps(http.StatusOK, controllers.LadoAutomationAccessResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/automations/{automationId}/access", id: "updateLadoAutomationAccess", tag: "lado",
			summary:    "Change an automation's access; writes makes LADO mode refuse to start it. Raising it to worker needs a human-presence proof for automation.access on the automation id; other changes need none",
			pathParams: []any{controllers.AutomationIDParam{}, controllers.LadoPresenceHeaderParam{}},
			reqBody:    controllers.UpdateLadoAutomationAccessRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoAutomationAccessResponse{}, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound),
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/automations/{automationId}/allowances", id: "updateLadoAutomationAllowances", tag: "lado",
			summary:    "Replace the extra commands, URL prefixes and tools of an automation's read-only sessions; a change needs a human-presence proof for automation.allowances on the automation id, and the same list as stored answers without one",
			pathParams: []any{controllers.AutomationIDParam{}, controllers.LadoPresenceHeaderParam{}},
			reqBody:    controllers.UpdateLadoAutomationAllowancesRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoAutomationAccessResponse{}, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/automations/{automationId}/run-reports", id: "listLadoAutomationRunReports", tag: "lado",
			summary:    "List the reports LADO closed an automation's runs with in a project in LADO mode, newest first",
			pathParams: []any{controllers.AutomationIDParam{}, controllers.LadoAutomationRunReportsQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoAutomationRunReportsResponse{}, http.StatusBadRequest, http.StatusNotFound),
		},
	}
}
