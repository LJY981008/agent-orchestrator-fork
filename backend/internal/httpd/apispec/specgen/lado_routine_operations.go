package specgen

// LADO fork: the routes of the routine list of LADO execution workers, a
// project's settings and its auto-approval records (issue #196). Their schema
// names join schemaNames here, as lado_automation_operations.go does.

import (
	"net/http"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
)

func init() {
	for defaultName, clean := range ladoRoutineSchemaNames {
		schemaNames[defaultName] = clean
	}
}

var ladoRoutineSchemaNames = map[string]string{
	"ControllersLadoRoutineSettingsResponse":      "LadoRoutineSettingsResponse",
	"ControllersUpdateLadoRoutineSettingsRequest": "UpdateLadoRoutineSettingsRequest",
	"ControllersLadoAutoApprovalBody":             "LadoAutoApprovalBody",
	"ControllersLadoAutoApprovalsResponse":        "LadoAutoApprovalsResponse",
}

// ladoRoutineOperations are the routine settings and auto-approval routes.
// Changing the settings takes X-LADO-Presence.
func ladoRoutineOperations() []operation {
	return []operation{
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/routine", id: "getLadoRoutineSettings", tag: "lado",
			summary:    "Get a project's routine list settings: whether LADO execution workers' routine commands run without asking (on by default), the commands the developer added, and the settings' sha256",
			pathParams: []any{controllers.LadoProjectIDParam{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoRoutineSettingsResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/projects/{projectId}/routine", id: "updateLadoRoutineSettings", tag: "lado",
			summary:    "Replace a project's routine list settings against the sha256 they were read at (409 when they changed); turning the list on or adding a command needs a human-presence proof for project.routine_settings on project=<id>;sha256=<new settings>, turning it off or removing commands needs none. Workers get the change at their next start or resume",
			pathParams: []any{controllers.LadoProjectIDParam{}, controllers.LadoPresenceHeaderParam{}},
			reqBody:    controllers.UpdateLadoRoutineSettingsRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoRoutineSettingsResponse{}, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/auto-approvals", id: "listLadoAutoApprovals", tag: "lado",
			summary:    "List the requests LADO allowed a project's execution workers without asking, newest first, for the last 30 days",
			pathParams: []any{controllers.LadoProjectIDParam{}, controllers.LadoAutoApprovalsQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoAutoApprovalsResponse{}, http.StatusBadRequest, http.StatusNotFound),
		},
	}
}
