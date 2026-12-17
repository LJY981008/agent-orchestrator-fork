package specgen

// LADO fork: the self-watch routes (issue #170). Their schema names join
// schemaNames here, as lado_bundle_operations.go does.

import (
	"net/http"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
)

func init() {
	for defaultName, clean := range ladoSelfWatchSchemaNames {
		schemaNames[defaultName] = clean
	}
}

var ladoSelfWatchSchemaNames = map[string]string{
	"ControllersLadoSelfIncidentIDParam":             "LadoSelfIncidentIDParam",
	"ControllersLadoSelfReportIncidentIDParam":       "LadoSelfReportIncidentIDParam",
	"ControllersUpdateLadoSelfWatchRequest":          "UpdateLadoSelfWatchRequest",
	"ControllersSetLadoSelfIncidentIgnoredRequest":   "SetLadoSelfIncidentIgnoredRequest",
	"ControllersSubmitLadoSelfAnalysisReportRequest": "SubmitLadoSelfAnalysisReportRequest",
	"ControllersLadoSelfWatchSettingsResponse":       "LadoSelfWatchSettingsResponse",
	"ControllersLadoSelfWatchTodayResponse":          "LadoSelfWatchTodayResponse",
	"ControllersLadoSelfIncidentResponse":            "LadoSelfIncidentResponse",
	"ControllersLadoSelfWatchResponse":               "LadoSelfWatchResponse",
}

// ladoSelfWatchOperations are the self-watch routes.
func ladoSelfWatchOperations() []operation {
	projectID := []any{controllers.LadoProjectIDParam{}}
	watch := controllers.LadoSelfWatchResponse{}
	incident := controllers.LadoSelfIncidentResponse{}
	return []operation{
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/self-watch", id: "getLadoSelfWatch", tag: "lado",
			summary:    "Get a project's self-watch settings, what it did in the last 24 hours and its incidents, newest first",
			pathParams: projectID,
			resps:      ladoResps(http.StatusOK, watch, http.StatusNotFound),
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/projects/{projectId}/self-watch", id: "updateLadoSelfWatch", tag: "lado",
			summary:    "Replace a project's self-watch settings. 400 LADO_SELF_WATCH_INVALID names the field (details.field); 409 LADO_SELF_WATCH_TAKEN when another project has it on (details.projectId)",
			pathParams: projectID,
			reqBody:    controllers.UpdateLadoSelfWatchRequest{},
			resps:      ladoResps(http.StatusOK, watch, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/projects/{projectId}/self-watch/incidents/{incidentId}/ignore", id: "setLadoSelfIncidentIgnored", tag: "lado",
			summary:    "Ignore a self-watch incident, or take it back: an ignored incident counts occurrences but is never analysed or filed. 404 LADO_SELF_INCIDENT_NOT_FOUND",
			pathParams: []any{controllers.LadoSelfIncidentIDParam{}},
			reqBody:    controllers.SetLadoSelfIncidentIgnoredRequest{},
			resps:      ladoResps(http.StatusOK, incident, http.StatusBadRequest, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/self-watch/incidents/{incidentId}/report", id: "submitLadoSelfAnalysisReport", tag: "lado",
			summary:    "Submit an analysis session's report on its incident. 400 LADO_SELF_REPORT_INVALID names the field (details.field); 409 LADO_SELF_ANALYSIS_CLOSED when the session is not the incident's running analysis",
			pathParams: []any{controllers.LadoSelfReportIncidentIDParam{}},
			reqBody:    controllers.SubmitLadoSelfAnalysisReportRequest{},
			resps:      ladoResps(http.StatusOK, incident, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict),
		},
	}
}
