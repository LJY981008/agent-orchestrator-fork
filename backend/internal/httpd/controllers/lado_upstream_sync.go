package controllers

// LADO fork: a project's upstream sync settings and its periodic check
// (issue #136). The setting names the git remote and branch of the
// repository the project was forked from: commit_messages leaves the commits
// that branch reaches out, and the periodic check counts the upstream's new
// commits and opens one sync issue and task, or tells the orchestrator.

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apispec"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
)

// LadoUpstreamSyncService serves a project's upstream sync
// (ladoupstream.Service). Get answers the defaults for a project that never
// saved a setting. Put saves the setting's remote, branch, checkEnabled and
// the numbers of in, pins the remote's URL itself and leaves the sync task
// and the last check as they are. CheckNow checks at once, whatever the
// interval, and answers the setting with that check's result.
//
// It returns apierr errors as they are, or the domain's: a
// *domain.LadoUpstreamSyncInvalidError (400 LADO_UPSTREAM_SYNC_INVALID with
// details.field), domain.ErrLadoUpstreamSyncNotFound (404
// LADO_UPSTREAM_SYNC_NOT_FOUND) and domain.ErrLadoUpstreamSyncFailed (500
// LADO_UPSTREAM_SYNC_FAILED).
type LadoUpstreamSyncService interface {
	Get(ctx context.Context, project domain.ProjectID) (domain.LadoUpstreamSync, error)
	Put(ctx context.Context, project domain.ProjectID, in domain.LadoUpstreamSync) (domain.LadoUpstreamSync, error)
	CheckNow(ctx context.Context, project domain.ProjectID) (domain.LadoUpstreamSync, error)
}

const (
	ladoUpstreamSyncPath      = "/api/v1/lado/projects/{projectId}/upstream-sync"
	ladoUpstreamSyncCheckPath = "/api/v1/lado/projects/{projectId}/upstream-sync/check"
)

func (c *LadoController) registerUpstreamSync(r chi.Router) {
	r.Get("/lado/projects/{projectId}/upstream-sync", c.getUpstreamSync)
	r.Put("/lado/projects/{projectId}/upstream-sync", c.putUpstreamSync)
	r.Post("/lado/projects/{projectId}/upstream-sync/check", c.checkUpstreamSync)
}

func (c *LadoController) getUpstreamSync(w http.ResponseWriter, r *http.Request) {
	if c.UpstreamSync == nil {
		apispec.NotImplemented(w, r, http.MethodGet, ladoUpstreamSyncPath)
		return
	}
	s, err := c.UpstreamSync.Get(r.Context(), ladoProjectID(r))
	writeLadoUpstreamSync(w, r, s, err)
}

func (c *LadoController) putUpstreamSync(w http.ResponseWriter, r *http.Request) {
	if c.UpstreamSync == nil {
		apispec.NotImplemented(w, r, http.MethodPut, ladoUpstreamSyncPath)
		return
	}
	var req UpdateLadoUpstreamSyncRequest
	if !decodeLadoBody(w, r, maxLadoSmallBody, &req) {
		return
	}
	project := ladoProjectID(r)
	in := domain.LadoUpstreamSync{
		ProjectID:        project,
		Remote:           req.Remote,
		Branch:           req.Branch,
		CheckEnabled:     req.CheckEnabled,
		IntervalDays:     req.IntervalDays,
		CommitThreshold:  req.CommitThreshold,
		OverlapThreshold: req.OverlapThreshold,
	}
	// The ranges and names are the domain's; refusing them here keeps the
	// service's remote reads for a setting that can be saved.
	if err := domain.ValidateLadoUpstreamSync(in); err != nil {
		writeLadoUpstreamSyncError(w, r, err)
		return
	}
	s, err := c.UpstreamSync.Put(r.Context(), project, in)
	writeLadoUpstreamSync(w, r, s, err)
}

func (c *LadoController) checkUpstreamSync(w http.ResponseWriter, r *http.Request) {
	if c.UpstreamSync == nil {
		apispec.NotImplemented(w, r, http.MethodPost, ladoUpstreamSyncCheckPath)
		return
	}
	s, err := c.UpstreamSync.CheckNow(r.Context(), ladoProjectID(r))
	writeLadoUpstreamSync(w, r, s, err)
}

func writeLadoUpstreamSync(w http.ResponseWriter, r *http.Request, s domain.LadoUpstreamSync, err error) {
	if err != nil {
		writeLadoUpstreamSyncError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoUpstreamSyncResponse(s))
}

// writeLadoUpstreamSyncError writes the service's apierr error as it is, and
// gives the domain's own errors their codes when they come back unwrapped.
func writeLadoUpstreamSyncError(w http.ResponseWriter, r *http.Request, err error) {
	var invalid *domain.LadoUpstreamSyncInvalidError
	switch {
	case errors.As(err, &invalid):
		envelope.WriteAPIError(w, r, http.StatusBadRequest, "bad_request", "LADO_UPSTREAM_SYNC_INVALID", invalid.Error(), map[string]any{"field": invalid.Field})
	case errors.Is(err, domain.ErrLadoUpstreamSyncNotFound):
		envelope.WriteAPIError(w, r, http.StatusNotFound, "not_found", "LADO_UPSTREAM_SYNC_NOT_FOUND", "Unknown project, or not a LADO project with one repository", nil)
	case errors.Is(err, domain.ErrLadoUpstreamSyncFailed):
		envelope.WriteAPIError(w, r, http.StatusInternalServerError, "internal", "LADO_UPSTREAM_SYNC_FAILED", "The upstream check could not read the remotes", nil)
	default:
		envelope.WriteError(w, r, err)
	}
}
