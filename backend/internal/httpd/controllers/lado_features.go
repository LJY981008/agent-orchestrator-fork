package controllers

// LADO fork: the feature status route (issue #278). An orchestrator reads it
// through `ao lado features` before it proposes a harness or a way of work.

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apispec"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladofeatures"
)

// LadoFeaturesService reads a project's LADO features
// (*ladofeatures.Service). An unknown project is apierr 404
// PROJECT_NOT_FOUND; any other failure is 500 LADO_PROJECT_LOAD_FAILED.
type LadoFeaturesService interface {
	Features(ctx context.Context, projectID domain.ProjectID) (ladofeatures.Status, error)
}

// LadoFeaturesController serves the feature status route.
type LadoFeaturesController struct {
	// Service reads the features; nil answers 501.
	Service LadoFeaturesService
	// Log records failures; nil discards them.
	Log *slog.Logger
}

const ladoFeaturesPath = "/api/v1/lado/projects/{projectId}/features"

// Register mounts the route.
func (c *LadoFeaturesController) Register(r chi.Router) {
	r.Get("/lado/projects/{projectId}/features", c.features)
}

func (c *LadoFeaturesController) features(w http.ResponseWriter, r *http.Request) {
	if c.Service == nil {
		apispec.NotImplemented(w, r, http.MethodGet, ladoFeaturesPath)
		return
	}
	project := ladoProjectID(r)
	status, err := c.Service.Features(r.Context(), project)
	if err != nil {
		var apiErr *apierr.Error
		if errors.As(err, &apiErr) {
			envelope.WriteError(w, r, err)
			return
		}
		if c.Log != nil {
			c.Log.Warn("LADO features route failed", "project", string(project), "error", err)
		}
		envelope.WriteErrorWithCode(w, r, err, "LADO_PROJECT_LOAD_FAILED", "Could not read the project's LADO features")
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoFeaturesResponse(status))
}

func ladoFeaturesResponse(status ladofeatures.Status) LadoFeaturesResponse {
	resp := LadoFeaturesResponse{
		ProjectID: string(status.ProjectID),
		LadoMode:  status.LadoMode,
		Features:  make([]LadoFeatureResponse, 0, len(status.Features)),
		ReadAt:    status.ReadAt.UTC(),
	}
	for _, f := range status.Features {
		resp.Features = append(resp.Features, LadoFeatureResponse{
			ID:       f.ID,
			Purpose:  f.Purpose,
			State:    string(f.State),
			Scope:    string(f.Scope),
			Mode:     f.Mode,
			Waiting:  f.Waiting,
			Material: f.Material,
			Settings: f.Settings,
			Error:    f.Error,
		})
	}
	return resp
}
