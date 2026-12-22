package specgen

// LADO fork: the skill proposal routes (issue #237, a follow-up of #236).
// Their schema names join schemaNames here, as lado_skill_operations.go does.
// The plan's contract names the proposal, run, settings and signal schemas
// without the Go types' Body and Response endings.

import (
	"net/http"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
)

func init() {
	for defaultName, clean := range ladoSkillProposalSchemaNames {
		schemaNames[defaultName] = clean
	}
}

var ladoSkillProposalSchemaNames = map[string]string{
	"ControllersLadoSkillProposalIDParam":          "LadoSkillProposalIDParam",
	"ControllersLadoSkillProposalsResponse":        "LadoSkillProposalsResponse",
	"ControllersLadoSkillProposalSettingsResponse": "LadoSkillProposalSettings",
	"ControllersLadoSkillProposalSettingsRequest":  "LadoSkillProposalSettingsRequest",
	"ControllersLadoSkillSignalBody":               "LadoSkillSignal",
	"ControllersLadoSkillProposalResponse":         "LadoSkillProposal",
	"ControllersLadoSkillProposalRunResponse":      "LadoSkillProposalRun",
	"ControllersLadoSkillProposalApproveRequest":   "LadoSkillProposalApproveRequest",
	"ControllersLadoSkillProposalRejectRequest":    "LadoSkillProposalRejectRequest",
}

// ladoSkillProposalOperations are the skill proposal routes.
func ladoSkillProposalOperations() []operation {
	project := []any{controllers.LadoProjectIDParam{}}
	proposalID := []any{controllers.LadoProjectIDParam{}, controllers.LadoSkillProposalIDParam{}}
	proposal := controllers.LadoSkillProposalResponse{}
	return []operation{
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/skill-proposals", id: "getLadoSkillProposals", tag: "lado",
			summary:    "Get a project's skill proposals: the settings (off by default), whether LADO can propose skills for the project, the proposals (pending first, then the latest decided, at most 50, each with its signals counted) and the latest 10 runs",
			pathParams: project,
			resps:      ladoResps(http.StatusOK, controllers.LadoSkillProposalsResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodPut, path: "/api/v1/lado/projects/{projectId}/skill-proposals/settings", id: "updateLadoSkillProposalSettings", tag: "lado",
			summary:    "Replace a project's settings of skill proposal runs; a value out of range is 400 LADO_SKILL_PROPOSAL_SETTINGS_INVALID",
			pathParams: project,
			reqBody:    controllers.LadoSkillProposalSettingsRequest{},
			resps:      ladoResps(http.StatusOK, controllers.LadoSkillProposalSettingsResponse{}, http.StatusBadRequest, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/projects/{projectId}/skill-proposals/runs", id: "requestLadoSkillProposalRun", tag: "lado",
			summary:    "Start a skill proposal run over the project now, scheduled runs on or off, and answer it running. The daemon runs one at a time: while a run holds that slot, that run is answered instead and nothing starts, and it may be another project's (see its projectId). 409 LADO_SKILL_PROPOSAL_DAILY_LIMIT when the runs of 24 hours that called the agent reached maxRunsPerDay, 409 LADO_SKILL_PROPOSAL_UNSUPPORTED when LADO cannot list the project's skills",
			pathParams: project,
			resps:      ladoResps(http.StatusAccepted, controllers.LadoSkillProposalRunResponse{}, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/projects/{projectId}/skill-proposals/{proposalId}/approve", id: "approveLadoSkillProposal", tag: "lado",
			summary:         "Approve a pending skill proposal: LADO files an issue in the project's repository, assigns the proposal's skill notes to its task and requests its plan. retry approves an interrupted approval again. 404 LADO_SKILL_PROPOSAL_NOT_FOUND, 409 LADO_SKILL_PROPOSAL_DECIDED, LADO_SKILL_PROPOSAL_STALE, LADO_SKILL_PROPOSAL_INTERRUPTED (without retry) and LADO_SKILL_UPKEEP_OPEN; the task service's errors pass through",
			pathParams:      proposalID,
			reqBody:         controllers.LadoSkillProposalApproveRequest{},
			optionalReqBody: true,
			resps:           ladoResps(http.StatusOK, proposal, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/projects/{projectId}/skill-proposals/{proposalId}/reject", id: "rejectLadoSkillProposal", tag: "lado",
			summary:    "Reject a pending or interrupted skill proposal with a reason; later runs do not count its signals for the same target again. 404 LADO_SKILL_PROPOSAL_NOT_FOUND, 409 LADO_SKILL_PROPOSAL_DECIDED",
			pathParams: proposalID,
			reqBody:    controllers.LadoSkillProposalRejectRequest{},
			resps:      ladoResps(http.StatusOK, proposal, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict),
		},
	}
}
