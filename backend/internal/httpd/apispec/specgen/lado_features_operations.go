package specgen

// LADO fork: the feature status route (issue #278). Its schema names join
// schemaNames here, as lado_knowledge_operations.go does.

import (
	"net/http"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
)

func init() {
	for defaultName, clean := range ladoFeaturesSchemaNames {
		schemaNames[defaultName] = clean
	}
}

var ladoFeaturesSchemaNames = map[string]string{
	"ControllersLadoFeaturesResponse": "LadoFeaturesResponse",
	"ControllersLadoFeatureResponse":  "LadoFeatureResponse",
}

// ladoFeaturesOperations are the feature status routes.
func ladoFeaturesOperations() []operation {
	return []operation{
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/features", id: "getLadoFeatures", tag: "lado",
			summary:    "Read whether each LADO feature is on for a project, the results it has waiting for the developer and the material piled up while it is off; counts only",
			pathParams: []any{controllers.LadoProjectIDParam{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoFeaturesResponse{}, http.StatusNotFound),
		},
	}
}
