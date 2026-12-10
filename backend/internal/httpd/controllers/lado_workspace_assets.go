package controllers

// LADO fork: which non-repository folders a workspace project's sessions get
// (issues #22, #137). The service runs the rule session start runs, so the
// settings card lists only folders a new session really receives.

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apispec"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoworkspaceassets"
)

// LadoWorkspaceAssetsService reads a project's asset folder list.
// *ladoworkspaceassets.Service implements it.
type LadoWorkspaceAssetsService interface {
	View(ctx context.Context, projectID domain.ProjectID) (ladoworkspaceassets.View, error)
}

const ladoProjectWorkspaceAssetsPath = "/api/v1/lado/projects/{projectId}/workspace-assets"

func (c *LadoController) registerWorkspaceAssets(r chi.Router) {
	r.Get("/lado/projects/{projectId}/workspace-assets", c.getProjectWorkspaceAssets)
}

func (c *LadoController) getProjectWorkspaceAssets(w http.ResponseWriter, r *http.Request) {
	if c.WorkspaceAssets == nil {
		apispec.NotImplemented(w, r, http.MethodGet, ladoProjectWorkspaceAssetsPath)
		return
	}
	projectID := ladoProjectID(r)
	view, err := c.WorkspaceAssets.View(r.Context(), projectID)
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoWorkspaceAssetsResponse(projectID, view))
}

func ladoWorkspaceAssetsResponse(projectID domain.ProjectID, view ladoworkspaceassets.View) LadoWorkspaceAssetsResponse {
	folders := make([]LadoWorkspaceAssetFolderResponse, 0, len(view.Folders))
	for _, folder := range view.Folders {
		folders = append(folders, LadoWorkspaceAssetFolderResponse{
			Path:     folder.RelativePath,
			Source:   string(folder.Source),
			Excluded: folder.Excluded,
		})
	}
	return LadoWorkspaceAssetsResponse{ProjectID: string(projectID), Applies: view.Applies, Folders: folders}
}
