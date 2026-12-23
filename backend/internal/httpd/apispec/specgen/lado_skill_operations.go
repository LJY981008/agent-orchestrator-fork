package specgen

// LADO fork: the routes of LADO workers' skill use and the skill notes they
// report (issue #236). Their schema names join schemaNames here, as
// lado_routine_operations.go does.

import (
	"net/http"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
)

func init() {
	for defaultName, clean := range ladoSkillSchemaNames {
		schemaNames[defaultName] = clean
	}
}

var ladoSkillSchemaNames = map[string]string{
	"ControllersLadoSkillUseResponse":    "LadoSkillUseResponse",
	"ControllersLadoSkillUseSessionBody": "LadoSkillUseSessionBody",
	"ControllersLadoSkillUseSkillBody":   "LadoSkillUseSkillBody",
	"ControllersLadoSkillUseExtraBody":   "LadoSkillUseExtraBody",
	"ControllersLadoSkillNotesResponse":  "LadoSkillNotesResponse",
	"ControllersLadoSkillNoteBody":       "LadoSkillNoteBody",
	"ControllersLadoSkillNoteRepoBody":   "LadoSkillNoteRepoBody",
	"ControllersLadoSkillUpkeepRequest":  "LadoSkillUpkeepRequest",
	"ControllersLadoSkillUpkeepResponse": "LadoSkillUpkeepResponse",
}

// ladoSkillOperations are the skill-use and skill-note routes.
func ladoSkillOperations() []operation {
	return []operation{
		{
			method: http.MethodGet, path: "/api/v1/lado/executions/{sessionId}/skill-use", id: "getLadoSkillUse", tag: "lado",
			summary:    "List whether the workers of a LADO execution's plan approval read the skills their plan named, and the extra skills they reported, one entry per session, with each skill's repository in a workspace project; empty when the project has no skill list or no session has a skill",
			pathParams: []any{controllers.LadoSessionIDParam{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoSkillUseResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodGet, path: "/api/v1/lado/projects/{projectId}/skill-notes", id: "listLadoSkillNotes", tag: "lado",
			summary:    "List a project's open skill notes (skills to fix and skills to make, reported by workers whose PR was approved), how many still wait for their PR, and the open upkeep task; a workspace project also gets them by repository and the repositories whose skills LADO could not read",
			pathParams: []any{controllers.LadoProjectIDParam{}},
			resps:      ladoResps(http.StatusOK, controllers.LadoSkillNotesResponse{}, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/projects/{projectId}/skill-notes/{noteId}/dismiss", id: "dismissLadoSkillNote", tag: "lado",
			summary:    "Dismiss one of a project's open skill notes (404 when the project has no such open note)",
			pathParams: []any{controllers.LadoProjectIDParam{}, controllers.LadoSkillNoteIDParam{}},
			resps:      ladoResps(http.StatusNoContent, nil, http.StatusNotFound),
		},
		{
			method: http.MethodPost, path: "/api/v1/lado/projects/{projectId}/skill-notes/upkeep", id: "createLadoSkillUpkeep", tag: "lado",
			summary:         "Make one LADO task, with no approved plan, that fixes the skills of all of a project's open skill notes, or in a workspace project of the open notes of the repository the body names, whose repository gets the issue; 400 LADO_SKILL_REPO_REQUIRED when a workspace's body names none, 409 LADO_SKILL_UPKEEP_OPEN while one is open, 409 LADO_SKILL_NOTES_EMPTY when there is no open note",
			pathParams:      []any{controllers.LadoProjectIDParam{}},
			reqBody:         controllers.LadoSkillUpkeepRequest{},
			optionalReqBody: true,
			resps:           ladoResps(http.StatusOK, controllers.LadoSkillUpkeepResponse{}, http.StatusBadRequest, http.StatusNotFound, http.StatusConflict),
		},
	}
}
