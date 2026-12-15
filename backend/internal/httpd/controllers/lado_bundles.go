package controllers

// LADO fork: approval bundle routes (issue #141,
// docs/LJY-PRD/adr/0021-approval-bundles.md). An orchestrator proposes the
// order of several approvals; proposing approves nothing. The developer
// approves the items they keep from the chat card with one human-presence
// proof, all of them or none, and each approved task starts only after the
// tasks it waits for merged. Like the rest of /api/v1/lado, the routes serve
// the loopback listener only.

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apispec"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladobundle"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// LadoBundleService serves approval bundles (ladobundle.Service). Its
// errors are apierr errors under LADO_BUNDLE_* codes, or the plan approval's
// own (LADO_PLAN_*, LADO_PRESENCE_*) for an item that fails them.
type LadoBundleService interface {
	Propose(ctx context.Context, in ladobundle.ProposeInput) (ladobundle.View, error)
	List(ctx context.Context, sessionID domain.SessionID) ([]ladobundle.View, error)
	Get(ctx context.Context, id domain.LadoApprovalBundleID) (ladobundle.View, error)
	Approve(ctx context.Context, in ladobundle.ApproveInput) (ladobundle.View, []ladotask.BundleApproval, error)
	Dismiss(ctx context.Context, id domain.LadoApprovalBundleID) (ladobundle.View, error)
}

const (
	ladoBundlesPath       = "/api/v1/lado/approval-bundles"
	ladoBundlePath        = ladoBundlesPath + "/{bundleId}"
	ladoBundleApprovePath = ladoBundlePath + "/approve"
	ladoBundleDismissPath = ladoBundlePath + "/dismiss"
	// maxLadoBundleProposalBody fits 20 stages of task refs and a note of
	// 2000 characters, every one escaped.
	maxLadoBundleProposalBody = 64 << 10
	// maxLadoBundleApprovalBody fits 20 items with their hashes and 40
	// released waits.
	maxLadoBundleApprovalBody = 32 << 10
)

func (c *LadoController) registerBundles(r chi.Router) {
	r.Post("/lado/approval-bundles", c.proposeBundle)
	r.Get("/lado/approval-bundles", c.listBundles)
	r.Get("/lado/approval-bundles/{bundleId}", c.getBundle)
	r.Post("/lado/approval-bundles/{bundleId}/approve", c.approveBundle)
	r.Post("/lado/approval-bundles/{bundleId}/dismiss", c.dismissBundle)
}

func (c *LadoController) proposeBundle(w http.ResponseWriter, r *http.Request) {
	if c.Bundles == nil {
		apispec.NotImplemented(w, r, http.MethodPost, ladoBundlesPath)
		return
	}
	var req CreateLadoApprovalBundleRequest
	if !decodeLadoBody(w, r, maxLadoBundleProposalBody, &req) {
		return
	}
	if req.SessionID == "" {
		writeLadoBundleInvalid(w, r, "sessionId", "Name the orchestrator session (AO_SESSION_ID).")
		return
	}
	view, err := c.Bundles.Propose(r.Context(), ladobundle.ProposeInput{
		SessionID: domain.SessionID(req.SessionID),
		Stages:    req.Stages,
		After:     req.After,
		Note:      req.Note,
	})
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusCreated, ladoBundleResponse(view))
}

func (c *LadoController) listBundles(w http.ResponseWriter, r *http.Request) {
	if c.Bundles == nil {
		apispec.NotImplemented(w, r, http.MethodGet, ladoBundlesPath)
		return
	}
	sessionID := r.URL.Query().Get("sessionId")
	if sessionID == "" {
		writeLadoBundleInvalid(w, r, "sessionId", "Name the orchestrator session whose bundles to list.")
		return
	}
	views, err := c.Bundles.List(r.Context(), domain.SessionID(sessionID))
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	resp := LadoApprovalBundleListResponse{Bundles: make([]LadoApprovalBundleResponse, 0, len(views))}
	for _, v := range views {
		resp.Bundles = append(resp.Bundles, ladoBundleResponse(v))
	}
	envelope.WriteJSON(w, http.StatusOK, resp)
}

func (c *LadoController) getBundle(w http.ResponseWriter, r *http.Request) {
	if c.Bundles == nil {
		apispec.NotImplemented(w, r, http.MethodGet, ladoBundlePath)
		return
	}
	view, err := c.Bundles.Get(r.Context(), ladoBundleID(r))
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoBundleResponse(view))
}

// approveBundle checks the presence proof before it decodes anything: a
// request without the desktop app's proof never reaches the service.
func (c *LadoController) approveBundle(w http.ResponseWriter, r *http.Request) {
	if c.Bundles == nil {
		apispec.NotImplemented(w, r, http.MethodPost, ladoBundleApprovePath)
		return
	}
	body, ok := readLadoPresenceBody(w, r, maxLadoBundleApprovalBody)
	if !ok {
		return
	}
	id := ladoBundleID(r)
	proof, err := c.verifyPresence(r, body, domain.LadoPresenceBundleApprove, string(id))
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	var req ApproveLadoApprovalBundleRequest
	if !decodeLadoBytes(w, r, body, &req) {
		return
	}
	in := ladobundle.ApproveInput{BundleID: id, Proof: proof, Items: make([]ladobundle.Choice, 0, len(req.Items))}
	for _, item := range req.Items {
		in.Items = append(in.Items, ladobundle.Choice{
			RevisionID:   domain.LadoPlanRevisionID(item.RevisionID),
			SHA256:       item.SHA256,
			PolicySHA256: item.PolicySHA256,
			Stage:        item.Stage,
		})
	}
	for _, task := range req.DropWaits {
		in.DropWaits = append(in.DropWaits, domain.LadoTaskID(task))
	}
	view, approvals, err := c.Bundles.Approve(r.Context(), in)
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	resp := LadoApprovalBundleApproveResponse{
		Bundle:    ladoBundleResponse(view),
		Approvals: make([]LadoApprovalBundleApprovalResponse, 0, len(approvals)),
	}
	for _, a := range approvals {
		resp.Approvals = append(resp.Approvals, LadoApprovalBundleApprovalResponse{
			RevisionID: string(a.RevisionID),
			TaskID:     string(a.TaskID),
			ApprovalID: string(a.ApprovalID),
			WaitsFor:   ladoTaskIDStrings(a.WaitsFor),
		})
	}
	envelope.WriteJSON(w, http.StatusOK, resp)
}

func (c *LadoController) dismissBundle(w http.ResponseWriter, r *http.Request) {
	if c.Bundles == nil {
		apispec.NotImplemented(w, r, http.MethodPost, ladoBundleDismissPath)
		return
	}
	view, err := c.Bundles.Dismiss(r.Context(), ladoBundleID(r))
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoBundleResponse(view))
}

func ladoBundleID(r *http.Request) domain.LadoApprovalBundleID {
	return domain.LadoApprovalBundleID(chi.URLParam(r, "bundleId"))
}

// writeLadoBundleInvalid refuses a request field with 400
// LADO_BUNDLE_INVALID.
func writeLadoBundleInvalid(w http.ResponseWriter, r *http.Request, field, message string) {
	envelope.WriteAPIError(w, r, http.StatusBadRequest, "bad_request", domain.LadoBundleInvalid, message, map[string]any{"field": field})
}

func ladoBundleResponse(v ladobundle.View) LadoApprovalBundleResponse {
	b := v.Bundle
	resp := LadoApprovalBundleResponse{
		ID:                    string(b.ID),
		ProjectID:             string(b.ProjectID),
		OrchestratorSessionID: string(b.OrchestratorSessionID),
		State:                 string(b.State),
		Note:                  b.Note,
		SupersededBy:          string(b.SupersededBy),
		SupersededCount:       b.SupersededCount,
		After:                 make([]LadoApprovalBundleTaskResponse, 0, len(v.After)),
		Items:                 make([]LadoApprovalBundleItemResponse, 0, len(v.Items)),
		CreatedAt:             b.CreatedAt,
		DecidedAt:             ladoOptionalTime(b.DecidedAt),
	}
	for _, t := range v.After {
		resp.After = append(resp.After, LadoApprovalBundleTaskResponse{
			TaskID: string(t.TaskID), Issue: string(t.Issue), Title: t.Title, State: string(t.State),
		})
	}
	for _, item := range v.Items {
		resp.Items = append(resp.Items, LadoApprovalBundleItemResponse{
			Position:       item.Item.Position,
			Stage:          item.Item.Stage,
			TaskID:         string(item.Item.TaskID),
			Issue:          string(item.Issue),
			Title:          item.Title,
			TaskState:      string(item.State),
			RevisionID:     string(item.Item.RevisionID),
			RevisionNumber: item.RevisionNumber,
			SHA256:         item.Item.RevisionSHA256,
			Risk:           string(item.Risk),
			Parts:          item.Parts,
			IssueChanged:   item.IssueChanged,
			Current:        item.Current,
			Approvable:     item.Approvable,
			ApprovalID:     string(item.Item.ApprovalID),
		})
	}
	return resp
}

func ladoTaskIDStrings(ids []domain.LadoTaskID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, string(id))
	}
	return out
}
