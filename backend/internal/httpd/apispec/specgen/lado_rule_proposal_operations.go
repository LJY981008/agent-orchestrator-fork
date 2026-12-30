package specgen

// LADO fork: the rule change proposal routes (issue #125, HAR-006 in
// docs/LJY-PRD/HARNESS.md §8). Their schema names join schemaNames here, as
// lado_knowledge_operations.go does.

import (
	"net/http"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
)

func init() {
	for defaultName, clean := range ladoRuleProposalSchemaNames {
		schemaNames[defaultName] = clean
	}
}

var ladoRuleProposalSchemaNames = map[string]string{
	"ControllersLadoRuleProposalIDParam":                "LadoRuleProposalIDParam",
	"ControllersListLadoRuleProposalsQuery":             "ListLadoRuleProposalsQuery",
	"ControllersListLadoRuleProposalRunsQuery":          "ListLadoRuleProposalRunsQuery",
	"ControllersLadoRuleProposalRangeResponse":          "LadoRuleProposalRangeResponse",
	"ControllersLadoRuleProposalSettingsRangesResponse": "LadoRuleProposalSettingsRangesResponse",
	"ControllersLadoRuleProposalSettingsResponse":       "LadoRuleProposalSettingsResponse",
	"ControllersUpdateLadoRuleProposalSettingsRequest":  "UpdateLadoRuleProposalSettingsRequest",
	"ControllersLadoRuleEvidenceResponse":               "LadoRuleEvidenceResponse",
	"ControllersLadoRuleCritiqueResponse":               "LadoRuleCritiqueResponse",
	"ControllersLadoRuleProposalResponse":               "LadoRuleProposalResponse",
	"ControllersLadoRuleProposalListResponse":           "LadoRuleProposalListResponse",
	"ControllersApproveLadoRuleProposalRequest":         "ApproveLadoRuleProposalRequest",
	"ControllersRejectLadoRuleProposalRequest":          "RejectLadoRuleProposalRequest",
	"ControllersRequestLadoRuleProposalRunRequest":      "RequestLadoRuleProposalRunRequest",
	"ControllersLadoRuleRefutedCandidateResponse":       "LadoRuleRefutedCandidateResponse",
	"ControllersLadoRuleProposalRunResponse":            "LadoRuleProposalRunResponse",
	"ControllersLadoRuleProposalRunListResponse":        "LadoRuleProposalRunListResponse",
	"ControllersLadoRuleFailureCaseResponse":            "LadoRuleFailureCaseResponse",
	"ControllersLadoRuleCheckResponse":                  "LadoRuleCheckResponse",
	"ControllersLadoRuleRuledOutResponse":               "LadoRuleRuledOutResponse",
	"ControllersLadoRuleIssueDraftResponse":             "LadoRuleIssueDraftResponse",
	"ControllersLadoRuleFilingResponse":                 "LadoRuleFilingResponse",
	"ControllersLadoRuleIssueApprovalRequest":           "LadoRuleIssueApprovalRequest",
}

// ladoRuleProposalOperations are the rule change proposal routes.
func ladoRuleProposalOperations() []operation {
	settings := controllers.LadoRuleProposalSettingsResponse{}
	proposalID := []any{controllers.LadoRuleProposalIDParam{}}
	proposal := controllers.LadoRuleProposalResponse{}
	return []operation{
		{
			method: http.MethodGet, path: "/api/v1/lado/rule-proposals/settings", id: "getLadoRuleProposalSettings", tag: "lado",
			summary: "Get the settings of rule proposal runs: the scheduled runs (off by default), their interval, window and limits, with the ranges",
			resps:   ladoResps(http.StatusOK, settings),
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/rule-proposals/settings", id: "updateLadoRuleProposalSettings", tag: "lado",
			summary: "Replace the settings of rule proposal runs; a value out of range is 400 LADO_RULE_PROPOSAL_SETTINGS_INVALID",
			reqBody: controllers.UpdateLadoRuleProposalSettingsRequest{},
			resps:   ladoResps(http.StatusOK, settings, http.StatusBadRequest),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/rule-proposals", id: "listLadoRuleProposals", tag: "lado",
			summary:    "List rule proposals newest first, at most 200; a pending proposal carries what approving it would reach, read again",
			pathParams: []any{controllers.ListLadoRuleProposalsQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoRuleProposalListResponse{}, http.StatusBadRequest),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/rule-proposals/runs", id: "listLadoRuleProposalRuns", tag: "lado",
			summary:    "List rule proposal runs newest first, at most 200, with the candidates each dropped and why",
			pathParams: []any{controllers.ListLadoRuleProposalRunsQuery{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoRuleProposalRunListResponse{}),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/rule-proposals/runs", id: "requestLadoRuleProposalRun", tag: "lado",
			summary: "Start a rule proposal run over one LADO project now, scheduled runs on or off, and answer it running; a running run of the project is answered instead. 409 LADO_RULE_PROPOSAL_LIMIT when the runs of 24 hours reached maxRunsPerDay",
			reqBody: controllers.RequestLadoRuleProposalRunRequest{},
			resps:   ladoResps(http.StatusAccepted, controllers.LadoRuleProposalRunResponse{}, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/rule-proposals/{proposalId}/approve", id: "approveLadoRuleProposal", tag: "lado",
			summary:    "Approve a pending rule proposal, with the developer's changes: an add proposal creates a prompt rule in the chosen scope, a retire proposal archives its target rule. 404 LADO_RULE_PROPOSAL_NOT_FOUND, 409 LADO_RULE_PROPOSAL_DECIDED, 409 LADO_RULE_PROPOSAL_STALE (the target rule changed), and the rule service's errors such as 409 LADO_RULE_CHANGED",
			pathParams: proposalID,
			reqBody:    controllers.ApproveLadoRuleProposalRequest{},
			resps:      ladoResps(http.StatusOK, proposal, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/rule-proposals/{proposalId}/reject", id: "rejectLadoRuleProposal", tag: "lado",
			summary:    "Reject a pending rule proposal with a reason; later runs do not propose its key again. 404 LADO_RULE_PROPOSAL_NOT_FOUND, 409 LADO_RULE_PROPOSAL_DECIDED",
			pathParams: proposalID,
			reqBody:    controllers.RejectLadoRuleProposalRequest{},
			resps:      ladoResps(http.StatusOK, proposal, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict),
		},
	}
}
