package specgen

// LADO fork: the send and refund gate routes (issue #282). Their schema
// names join schemaNames here, as lado_bundle_operations.go does.

import (
	"net/http"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
)

func init() {
	for defaultName, clean := range ladoSendPermitSchemaNames {
		schemaNames[defaultName] = clean
	}
}

var ladoSendPermitSchemaNames = map[string]string{
	"ControllersLadoSendPermitIDParam":       "LadoSendPermitIDParam",
	"ControllersListLadoSendPermitsQuery":    "ListLadoSendPermitsQuery",
	"ControllersLadoSendItem":                "LadoSendItem",
	"ControllersLadoSendPermitItem":          "LadoSendPermitItem",
	"ControllersLadoSendPermit":              "LadoSendPermit",
	"ControllersLadoSendCheckRequest":        "LadoSendCheckRequest",
	"ControllersLadoSendCheckResponse":       "LadoSendCheckResponse",
	"ControllersCreateLadoSendPermitRequest": "CreateLadoSendPermitRequest",
	"ControllersLadoSendPermitEnvelope":      "LadoSendPermitEnvelope",
	"ControllersListLadoSendPermitsResponse": "ListLadoSendPermitsResponse",
	"ControllersDecideLadoSendPermitRequest": "DecideLadoSendPermitRequest",
}

// ladoSendPermitOperations are the send check and send permit routes.
// Approving a permit takes X-LADO-Presence; nothing else does.
func ladoSendPermitOperations() []operation {
	permit := []any{controllers.LadoSendPermitIDParam{}}
	permitPresence := []any{controllers.LadoSendPermitIDParam{}, controllers.LadoPresenceHeaderParam{}}
	return []operation{
		{
			method: http.MethodPost, path: "/api/v1/lado/send-checks", id: "checkLadoSend", tag: "lado",
			summary: "Ask whether the message sends and refunds of one tool call may run. allow uses the developer's permits once, all items together or none; ask makes a pending permit, or returns the pending one with the same items; declined means the developer declined one of them in this session. The same toolUseId gets the same answer again. Permits live in memory and are gone after a daemon restart",
			reqBody: controllers.LadoSendCheckRequest{},
			resps:   ladoResps(http.StatusOK, controllers.LadoSendCheckResponse{}, http.StatusBadRequest, http.StatusNotFound, http.StatusTooManyRequests, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/send-permits", id: "createLadoSendPermit", tag: "lado",
			summary: "Declare sends and refunds a session asks the developer to allow ahead, each with its recipient; a pending declaration with the same items is returned instead of a new one",
			reqBody: controllers.CreateLadoSendPermitRequest{},
			resps:   ladoResps(http.StatusOK, controllers.LadoSendPermitEnvelope{}, http.StatusBadRequest, http.StatusNotFound, http.StatusTooManyRequests, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/send-permits", id: "listLadoSendPermits", tag: "lado",
			summary:    "List the send permits of a project, a session or both, oldest first; 400 INVALID_QUERY without either",
			pathParams: []any{controllers.ListLadoSendPermitsQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.ListLadoSendPermitsResponse{}, http.StatusBadRequest),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/send-permits/{permitId}", id: "getLadoSendPermit", tag: "lado",
			summary:    "Get one send permit with its items as they bind; 404 LADO_SEND_PERMIT_NOT_FOUND",
			pathParams: permit,
			resps:      ladoResps(http.StatusOK, controllers.LadoSendPermitEnvelope{}, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/send-permits/{permitId}/approve", id: "approveLadoSendPermit", tag: "lado",
			summary:    "Allow a pending or declined send permit; each item then passes once. Needs a human-presence proof for send.permit on <permitId>:<sha256>; 403 LADO_PRESENCE_REQUIRED or LADO_PRESENCE_REPLAYED without a fresh one, 409 LADO_SEND_PERMIT_CHANGED when sha256 differs and LADO_SEND_PERMIT_NOT_OPEN for an approved or used one. The session is told to do it again",
			pathParams: permitPresence,
			reqBody:    controllers.DecideLadoSendPermitRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoSendPermitEnvelope{}, http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/send-permits/{permitId}/decline", id: "declineLadoSendPermit", tag: "lado",
			summary:    "Decline a pending send permit, or an approved one not used up; the session is told not to do it again. 409 LADO_SEND_PERMIT_CHANGED when sha256 differs and LADO_SEND_PERMIT_NOT_OPEN for a used or declined one",
			pathParams: permit,
			reqBody:    controllers.DecideLadoSendPermitRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoSendPermitEnvelope{}, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict),
		},
	}
}
