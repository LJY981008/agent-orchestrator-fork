package specgen

// LADO fork: the approval bundle routes (issue #141,
// docs/LJY-PRD/adr/0021-approval-bundles.md). Their schema names join
// schemaNames here, as lado_knowledge_operations.go does.

import (
	"net/http"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
)

func init() {
	for defaultName, clean := range ladoBundleSchemaNames {
		schemaNames[defaultName] = clean
	}
}

var ladoBundleSchemaNames = map[string]string{
	"ControllersLadoApprovalBundleIDParam":            "LadoApprovalBundleIDParam",
	"ControllersListLadoApprovalBundlesQuery":         "ListLadoApprovalBundlesQuery",
	"ControllersCreateLadoApprovalBundleRequest":      "CreateLadoApprovalBundleRequest",
	"ControllersApproveLadoApprovalBundleRequest":     "ApproveLadoApprovalBundleRequest",
	"ControllersApproveLadoApprovalBundleItemRequest": "ApproveLadoApprovalBundleItemRequest",
	"ControllersLadoApprovalBundleTaskResponse":       "LadoApprovalBundleTaskResponse",
	"ControllersLadoApprovalBundleItemResponse":       "LadoApprovalBundleItemResponse",
	"ControllersLadoApprovalBundleResponse":           "LadoApprovalBundleResponse",
	"ControllersLadoApprovalBundleListResponse":       "LadoApprovalBundleListResponse",
	"ControllersLadoApprovalBundleApprovalResponse":   "LadoApprovalBundleApprovalResponse",
	"ControllersLadoApprovalBundleApproveResponse":    "LadoApprovalBundleApproveResponse",
}

// ladoBundleOperations are the approval bundle routes.
func ladoBundleOperations() []operation {
	bundleID := []any{controllers.LadoApprovalBundleIDParam{}}
	bundle := controllers.LadoApprovalBundleResponse{}
	return []operation{
		{
			method: http.MethodPost, path: "/api/v1/lado/approval-bundles", id: "proposeLadoApprovalBundle", tag: "lado",
			summary: "Propose an approval bundle: the order in which the developer may approve several tasks' latest plans, as stages, and tasks outside it to wait for. Only a live Chat orchestrator of a project in LADO mode may propose (403 LADO_BUNDLE_NOT_ORCHESTRATOR, 409 LADO_BUNDLE_TERMINAL_ORCHESTRATOR, 409 LADO_BUNDLE_NOT_LADO_PROJECT); each task's latest plan must be approvable now (409 LADO_BUNDLE_TASK_NOT_APPROVABLE). Proposing approves and queues nothing and replaces the orchestrator's open proposal",
			reqBody: controllers.CreateLadoApprovalBundleRequest{},
			resps:   ladoResps(http.StatusCreated, bundle, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/approval-bundles", id: "listLadoApprovalBundles", tag: "lado",
			summary:    "List an orchestrator's open approval bundles and those decided in the last 24 hours, newest first, each item read again: whether its revision is still the latest, may be approved now and whether its issue changed",
			pathParams: []any{controllers.ListLadoApprovalBundlesQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoApprovalBundleListResponse{}, http.StatusBadRequest),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/approval-bundles/{bundleId}", id: "getLadoApprovalBundle", tag: "lado",
			summary:    "Get one approval bundle with its items read again",
			pathParams: bundleID,
			resps:      ladoResps(http.StatusOK, bundle, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/approval-bundles/{bundleId}/approve", id: "approveLadoApprovalBundle", tag: "lado",
			summary:    "Approve the items the developer keeps of an open bundle with one human-presence proof from the AO desktop app (action plan.bundle_approve, subject the bundle id): all of them or none. Each item takes the checks of a single plan approval; a task waits for the after tasks and the tasks of every earlier stage of the bundle, left out or not, minus dropWaits. 409 LADO_BUNDLE_NOT_PROPOSED, 400 LADO_BUNDLE_ITEM_UNKNOWN or LADO_BUNDLE_WAIT_UNKNOWN for a choice outside the bundle, 409 LADO_BUNDLE_WAIT_CYCLE when the waits would loop through another bundle's approval",
			pathParams: []any{controllers.LadoApprovalBundleIDParam{}, controllers.LadoPresenceHeaderParam{}},
			reqBody:    controllers.ApproveLadoApprovalBundleRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoApprovalBundleApproveResponse{}, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/approval-bundles/{bundleId}/dismiss", id: "dismissLadoApprovalBundle", tag: "lado",
			summary:    "Dismiss an open approval bundle; nothing is approved. 409 LADO_BUNDLE_NOT_PROPOSED once it was decided",
			pathParams: bundleID,
			resps:      ladoResps(http.StatusOK, bundle, http.StatusNotFound, http.StatusConflict),
		},
	}
}
