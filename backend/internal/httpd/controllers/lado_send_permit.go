package controllers

// LADO fork (issue #282): the developer's permits for a message send or a
// refund. The pre-tool-use gate asks send-checks; approving a permit needs
// the desktop app's human-presence proof, declining does not since it lets
// nothing out. The routes live under /api/v1/lado, which the LAN listener
// refuses.

import (
	"context"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apispec"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopresence"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladosendpermit"
)

// LadoSendPermitService keeps the send and refund permits.
type LadoSendPermitService interface {
	Check(ctx context.Context, sessionID, toolUseID string, items []ladosendpermit.Item) (ladosendpermit.Check, error)
	Declare(ctx context.Context, sessionID string, items []ladosendpermit.Item) (ladosendpermit.Permit, error)
	List(projectID, sessionID string) []ladosendpermit.Permit
	Get(id string) (ladosendpermit.Permit, error)
	Approve(ctx context.Context, id, sha string, presence ladosendpermit.Presence) (ladosendpermit.Permit, error)
	Decline(ctx context.Context, id, sha string) (ladosendpermit.Permit, error)
}

// LadoSendPermitsController serves /api/v1/lado/send-checks and
// /api/v1/lado/send-permits.
type LadoSendPermitsController struct {
	// Svc keeps the permits; nil answers 501.
	Svc LadoSendPermitService
	// Presence checks the proofs; nil refuses an approval with 403
	// LADO_PRESENCE_UNAVAILABLE.
	Presence LadoPresence
}

const (
	ladoSendChecksPath          = "/api/v1/lado/send-checks"
	ladoSendPermitsPath         = "/api/v1/lado/send-permits"
	ladoSendPermitPath          = "/api/v1/lado/send-permits/{permitId}"
	ladoSendPermitApprovePath   = "/api/v1/lado/send-permits/{permitId}/approve"
	ladoSendPermitDeclinePath   = "/api/v1/lado/send-permits/{permitId}/decline"
	maxLadoSendItemsBody        = 6 << 20
	maxLadoSendPermitDecideBody = 4 << 10
)

// Register mounts the routes.
func (c *LadoSendPermitsController) Register(r chi.Router) {
	r.Post("/lado/send-checks", c.check)
	r.Post("/lado/send-permits", c.declare)
	r.Get("/lado/send-permits", c.list)
	r.Get("/lado/send-permits/{permitId}", c.get)
	r.Post("/lado/send-permits/{permitId}/approve", c.approve)
	r.Post("/lado/send-permits/{permitId}/decline", c.decline)
}

func (c *LadoSendPermitsController) ready(w http.ResponseWriter, r *http.Request, method, path string) bool {
	if c.Svc == nil {
		apispec.NotImplemented(w, r, method, path)
		return false
	}
	return true
}

func (c *LadoSendPermitsController) check(w http.ResponseWriter, r *http.Request) {
	if !c.ready(w, r, http.MethodPost, ladoSendChecksPath) {
		return
	}
	body, ok := readLadoPresenceBody(w, r, maxLadoSendItemsBody)
	if !ok {
		return
	}
	var req LadoSendCheckRequest
	if !decodeLadoBytes(w, r, body, &req) {
		return
	}
	answer, err := c.Svc.Check(r.Context(), req.SessionID, req.ToolUseID, ladoSendItems(req.Items))
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, LadoSendCheckResponse{Decision: answer.Decision, PermitID: answer.PermitID, Reason: answer.Reason})
}

func (c *LadoSendPermitsController) declare(w http.ResponseWriter, r *http.Request) {
	if !c.ready(w, r, http.MethodPost, ladoSendPermitsPath) {
		return
	}
	body, ok := readLadoPresenceBody(w, r, maxLadoSendItemsBody)
	if !ok {
		return
	}
	var req CreateLadoSendPermitRequest
	if !decodeLadoBytes(w, r, body, &req) {
		return
	}
	permit, err := c.Svc.Declare(r.Context(), req.SessionID, ladoSendItems(req.Items))
	c.writePermit(w, r, &permit, err)
}

func (c *LadoSendPermitsController) list(w http.ResponseWriter, r *http.Request) {
	if !c.ready(w, r, http.MethodGet, ladoSendPermitsPath) {
		return
	}
	project := strings.TrimSpace(r.URL.Query().Get("projectId"))
	session := strings.TrimSpace(r.URL.Query().Get("sessionId"))
	if project == "" && session == "" {
		envelope.WriteError(w, r, apierr.Invalid("INVALID_QUERY", "projectId or sessionId is required", nil))
		return
	}
	permits := c.Svc.List(project, session)
	out := ListLadoSendPermitsResponse{Permits: make([]LadoSendPermit, 0, len(permits))}
	for i := range permits {
		out.Permits = append(out.Permits, ladoSendPermitResponse(&permits[i]))
	}
	envelope.WriteJSON(w, http.StatusOK, out)
}

func (c *LadoSendPermitsController) get(w http.ResponseWriter, r *http.Request) {
	if !c.ready(w, r, http.MethodGet, ladoSendPermitPath) {
		return
	}
	permit, err := c.Svc.Get(chi.URLParam(r, "permitId"))
	c.writePermit(w, r, &permit, err)
}

func (c *LadoSendPermitsController) approve(w http.ResponseWriter, r *http.Request) {
	if !c.ready(w, r, http.MethodPost, ladoSendPermitApprovePath) {
		return
	}
	body, sha, ok := c.decision(w, r)
	if !ok {
		return
	}
	permit, err := c.Svc.Approve(r.Context(), chi.URLParam(r, "permitId"), sha, c.presence(r, body))
	c.writePermit(w, r, &permit, err)
}

func (c *LadoSendPermitsController) decline(w http.ResponseWriter, r *http.Request) {
	if !c.ready(w, r, http.MethodPost, ladoSendPermitDeclinePath) {
		return
	}
	_, sha, ok := c.decision(w, r)
	if !ok {
		return
	}
	permit, err := c.Svc.Decline(r.Context(), chi.URLParam(r, "permitId"), sha)
	c.writePermit(w, r, &permit, err)
}

func (c *LadoSendPermitsController) decision(w http.ResponseWriter, r *http.Request) ([]byte, string, bool) {
	body, ok := readLadoPresenceBody(w, r, maxLadoSendPermitDecideBody)
	if !ok {
		return nil, "", false
	}
	var req DecideLadoSendPermitRequest
	if !decodeLadoBytes(w, r, body, &req) {
		return nil, "", false
	}
	if strings.TrimSpace(req.SHA256) == "" {
		envelope.WriteError(w, r, apierr.Invalid("INVALID_JSON", "sha256 is required", nil))
		return nil, "", false
	}
	return body, req.SHA256, true
}

func (c *LadoSendPermitsController) writePermit(w http.ResponseWriter, r *http.Request, permit *ladosendpermit.Permit, err error) {
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, LadoSendPermitEnvelope{Permit: ladoSendPermitResponse(permit)})
}

// presence checks the request's proof over exactly the bytes read, for the
// action and subject the service computed.
func (c *LadoSendPermitsController) presence(r *http.Request, body []byte) ladosendpermit.Presence {
	return func(action, subject string) (domain.LadoPresenceProof, error) {
		if c.Presence == nil {
			return domain.LadoPresenceProof{}, apierr.Forbidden("LADO_PRESENCE_UNAVAILABLE", "This change needs the AO desktop app.")
		}
		proof, err := c.Presence.Verify(r.Header.Get(ladopresence.Header), r.Method, r.URL.EscapedPath(), body, action, subject)
		if err != nil {
			return domain.LadoPresenceProof{}, err
		}
		if proof.Action != action || proof.SubjectID != subject {
			return domain.LadoPresenceProof{}, apierr.Forbidden("LADO_PRESENCE_REQUIRED", "The confirmation does not match this permit.")
		}
		return proof, nil
	}
}

func ladoSendItems(in []LadoSendItem) []ladosendpermit.Item {
	out := make([]ladosendpermit.Item, 0, len(in))
	for i := range in {
		item := &in[i]
		out = append(out, ladosendpermit.Item{
			Kind: item.Kind, Via: item.Via, Place: item.Place, Page: item.Page,
			To: item.To, ToKnown: item.ToKnown, Content: item.Content, Summary: item.Summary,
		})
	}
	return out
}

func ladoSendPermitResponse(permit *ladosendpermit.Permit) LadoSendPermit {
	out := LadoSendPermit{
		ID: permit.ID, SessionID: permit.SessionID, ProjectID: permit.ProjectID, Source: permit.Source,
		Status: permit.Status, SHA256: permit.SHA256, CreatedAt: permit.CreatedAt,
		Items: make([]LadoSendPermitItem, 0, len(permit.Items)),
	}
	for i := range permit.Items {
		item := &permit.Items[i]
		out.Items = append(out.Items, LadoSendPermitItem{
			Kind: item.Kind, Via: item.Via, Place: item.Place, Page: item.Page, To: item.To,
			ToKnown: item.ToKnown, Content: item.Content, Summary: item.Summary, Used: item.Used,
		})
	}
	return out
}
