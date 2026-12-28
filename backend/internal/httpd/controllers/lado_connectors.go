package controllers

// LADO fork (issue #253): who may use a connector and the Slack drafts
// waiting for the developer. Changing the access and approving a draft need
// the desktop app's human-presence proof; reading, listing and declining do
// not, since they let nothing out. There is no CLI or ao tool route for an
// approval. The routes live under /api/v1/lado, which the LAN listener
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
	"github.com/aoagents/agent-orchestrator/backend/internal/service/connectors"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopresence"
)

// LadoConnectorService is the LADO part of the connector service, kept apart
// from ConnectorService so that interface stays upstream's.
type LadoConnectorService interface {
	LadoAccess(ctx context.Context, ref string) (connectors.LadoAccess, error)
	SetLadoAccess(ctx context.Context, ref string, in connectors.AccessInput, presence connectors.Presence) (connectors.LadoAccess, error)
	LadoRedirectURLs() (httpURL, httpsURL string)
	SlackDrafts(sessionID string) []connectors.SlackDraft
	SlackDraft(id string) (connectors.SlackDraft, error)
	DeclineSlackDraft(id string) (connectors.SlackDraft, error)
	ApproveSlackDraftAsHuman(ctx context.Context, id, sha string, presence connectors.Presence) (connectors.SlackDraft, error)
}

// LadoConnectorsController serves /api/v1/lado/connectors.
type LadoConnectorsController struct {
	// Svc is the connector service; nil answers 501.
	Svc LadoConnectorService
	// Presence checks the proofs; nil refuses the changes that need one with
	// 403 LADO_PRESENCE_UNAVAILABLE.
	Presence LadoPresence
}

const (
	ladoConnectorAccessPath       = "/api/v1/lado/connectors/{connectorId}/access"
	ladoConnectorRedirectsPath    = "/api/v1/lado/connectors/redirects"
	ladoSlackDraftsPath           = "/api/v1/lado/connectors/slack/drafts"
	ladoSlackDraftPath            = "/api/v1/lado/connectors/slack/drafts/{draftId}"
	ladoSlackDraftApprovePath     = "/api/v1/lado/connectors/slack/drafts/{draftId}/approve"
	ladoSlackDraftDeclinePath     = "/api/v1/lado/connectors/slack/drafts/{draftId}/decline"
	maxLadoConnectorAccessBody    = 512 << 10
	maxLadoSlackDraftApproveBody  = 4 << 10
	ladoConnectorPresenceRequired = "LADO_PRESENCE_REQUIRED"
)

// Register mounts the routes.
func (c *LadoConnectorsController) Register(r chi.Router) {
	r.Get("/lado/connectors/redirects", c.redirects)
	r.Get("/lado/connectors/slack/drafts", c.listDrafts)
	r.Get("/lado/connectors/slack/drafts/{draftId}", c.getDraft)
	r.Post("/lado/connectors/slack/drafts/{draftId}/approve", c.approveDraft)
	r.Post("/lado/connectors/slack/drafts/{draftId}/decline", c.declineDraft)
	r.Get("/lado/connectors/{connectorId}/access", c.getAccess)
	r.Put("/lado/connectors/{connectorId}/access", c.putAccess)
}

func (c *LadoConnectorsController) ready(w http.ResponseWriter, r *http.Request, method, path string) bool {
	if c.Svc == nil {
		apispec.NotImplemented(w, r, method, path)
		return false
	}
	return true
}

func (c *LadoConnectorsController) redirects(w http.ResponseWriter, r *http.Request) {
	if !c.ready(w, r, http.MethodGet, ladoConnectorRedirectsPath) {
		return
	}
	httpURL, httpsURL := c.Svc.LadoRedirectURLs()
	envelope.WriteJSON(w, http.StatusOK, LadoConnectorRedirectsResponse{HTTP: httpURL, HTTPS: httpsURL})
}

func (c *LadoConnectorsController) getAccess(w http.ResponseWriter, r *http.Request) {
	if !c.ready(w, r, http.MethodGet, ladoConnectorAccessPath) {
		return
	}
	access, err := c.Svc.LadoAccess(r.Context(), chi.URLParam(r, "connectorId"))
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoAccessResponse(&access))
}

func (c *LadoConnectorsController) putAccess(w http.ResponseWriter, r *http.Request) {
	if !c.ready(w, r, http.MethodPut, ladoConnectorAccessPath) {
		return
	}
	body, ok := readLadoPresenceBody(w, r, maxLadoConnectorAccessBody)
	if !ok {
		return
	}
	var req UpdateLadoConnectorAccessRequest
	if !decodeLadoBytes(w, r, body, &req) {
		return
	}
	in := connectors.AccessInput{
		Receivers: connectors.Receivers(req.Receivers), BaseSHA256: req.BaseSHA256,
		Channels: make(map[string][]connectors.SlackChannel, len(req.Channels)),
	}
	for project, channels := range req.Channels {
		for _, channel := range channels {
			in.Channels[project] = append(in.Channels[project], connectors.SlackChannel{ID: channel.ID, Name: channel.Name})
		}
	}
	access, err := c.Svc.SetLadoAccess(r.Context(), chi.URLParam(r, "connectorId"), in, c.presence(r, body))
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoAccessResponse(&access))
}

func (c *LadoConnectorsController) listDrafts(w http.ResponseWriter, r *http.Request) {
	if !c.ready(w, r, http.MethodGet, ladoSlackDraftsPath) {
		return
	}
	session := strings.TrimSpace(r.URL.Query().Get("sessionId"))
	if session == "" {
		envelope.WriteError(w, r, apierr.Invalid("INVALID_SESSION_ID", "sessionId is required", nil))
		return
	}
	drafts := c.Svc.SlackDrafts(session)
	out := ListLadoSlackDraftsResponse{Drafts: make([]LadoSlackDraftResponse, 0, len(drafts))}
	for i := range drafts {
		out.Drafts = append(out.Drafts, ladoSlackDraftResponse(&drafts[i]))
	}
	envelope.WriteJSON(w, http.StatusOK, out)
}

func (c *LadoConnectorsController) getDraft(w http.ResponseWriter, r *http.Request) {
	if !c.ready(w, r, http.MethodGet, ladoSlackDraftPath) {
		return
	}
	draft, err := c.Svc.SlackDraft(chi.URLParam(r, "draftId"))
	c.writeDraft(w, r, &draft, err)
}

func (c *LadoConnectorsController) declineDraft(w http.ResponseWriter, r *http.Request) {
	if !c.ready(w, r, http.MethodPost, ladoSlackDraftDeclinePath) {
		return
	}
	draft, err := c.Svc.DeclineSlackDraft(chi.URLParam(r, "draftId"))
	c.writeDraft(w, r, &draft, err)
}

func (c *LadoConnectorsController) approveDraft(w http.ResponseWriter, r *http.Request) {
	if !c.ready(w, r, http.MethodPost, ladoSlackDraftApprovePath) {
		return
	}
	body, ok := readLadoPresenceBody(w, r, maxLadoSlackDraftApproveBody)
	if !ok {
		return
	}
	var req ApproveLadoSlackDraftRequest
	if !decodeLadoBytes(w, r, body, &req) {
		return
	}
	if strings.TrimSpace(req.SHA256) == "" {
		envelope.WriteError(w, r, apierr.Invalid("INVALID_JSON", "sha256 is required", nil))
		return
	}
	draft, err := c.Svc.ApproveSlackDraftAsHuman(r.Context(), chi.URLParam(r, "draftId"), req.SHA256, c.presence(r, body))
	c.writeDraft(w, r, &draft, err)
}

func (c *LadoConnectorsController) writeDraft(w http.ResponseWriter, r *http.Request, draft *connectors.SlackDraft, err error) {
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, LadoSlackDraftEnvelope{Draft: ladoSlackDraftResponse(draft)})
}

// presence checks the request's proof over exactly the bytes read, for the
// action and subject the service computed. A proof of another action or
// subject is refused.
func (c *LadoConnectorsController) presence(r *http.Request, body []byte) connectors.Presence {
	return func(action, subject string) (domain.LadoPresenceProof, error) {
		if c.Presence == nil {
			return domain.LadoPresenceProof{}, apierr.Forbidden("LADO_PRESENCE_UNAVAILABLE", "This change needs the AO desktop app.")
		}
		proof, err := c.Presence.Verify(r.Header.Get(ladopresence.Header), r.Method, r.URL.EscapedPath(), body, action, subject)
		if err != nil {
			return domain.LadoPresenceProof{}, err
		}
		if proof.Action != action || proof.SubjectID != subject {
			return domain.LadoPresenceProof{}, apierr.Forbidden(ladoConnectorPresenceRequired, "The confirmation does not match this change.")
		}
		return proof, nil
	}
}

func ladoAccessResponse(access *connectors.LadoAccess) LadoConnectorAccessResponse {
	out := LadoConnectorAccessResponse{
		ConnectorID: access.ConnectorID, Name: access.Name, Receivers: string(access.Receivers), Slack: access.Slack,
		Identity: ladoSlackIdentity(access.Identity), SHA256: access.SHA256,
		Channels: make(map[string][]LadoSlackChannel, len(access.Channels)),
		Blocked:  make([]LadoBlockedTool, 0, len(access.Blocked)),
	}
	for project, channels := range access.Channels {
		list := make([]LadoSlackChannel, 0, len(channels))
		for _, channel := range channels {
			list = append(list, LadoSlackChannel{ID: channel.ID, Name: channel.Name})
		}
		out.Channels[project] = list
	}
	for _, tool := range access.Blocked {
		out.Blocked = append(out.Blocked, LadoBlockedTool{Name: tool.Name, Args: nonNil(tool.Args), Reason: tool.Reason})
	}
	return out
}

func ladoSlackIdentity(identity *connectors.SlackIdentity) *LadoSlackIdentity {
	if identity == nil {
		return nil
	}
	out := &LadoSlackIdentity{TeamID: identity.TeamID, TeamName: identity.TeamName, UserID: identity.UserID, UserName: identity.UserName}
	if !identity.CheckedAt.IsZero() {
		at := identity.CheckedAt
		out.CheckedAt = &at
	}
	return out
}

func ladoSlackDraftResponse(draft *connectors.SlackDraft) LadoSlackDraftResponse {
	out := LadoSlackDraftResponse{
		ID: draft.ID, SessionID: draft.SessionID, ProjectID: draft.ProjectID,
		ConnectorID: draft.ConnectorID, ConnectorName: draft.ConnectorName,
		Channel: LadoSlackChannel{ID: draft.Channel.ID, Name: draft.Channel.Name},
		Thread:  draft.Thread, Text: draft.Text, SHA256: draft.SHA256, State: string(draft.State), Detail: draft.Detail,
		CreatedAt: draft.CreatedAt, ExpiresAt: draft.ExpiresAt,
	}
	if identity := ladoSlackIdentity(&draft.Identity); identity != nil {
		out.Identity = *identity
	}
	if !draft.FinishedAt.IsZero() {
		at := draft.FinishedAt
		out.FinishedAt = &at
	}
	return out
}

// ladoConnectorInfo is the LADO part of a connector response, without the
// client secret.
func ladoConnectorInfo(lado *connectors.LadoConnector) *LadoConnectorInfo {
	out := &LadoConnectorInfo{Receivers: string(lado.Receivers), Slack: lado.Slack, Identity: ladoSlackIdentity(lado.Identity)}
	if lado.AppClientID != "" {
		out.App = &LadoConnectorAppResponse{
			ClientID: lado.AppClientID, SecretSaved: lado.AppSecretSaved, Redirect: string(lado.Redirect),
			RedirectURL: lado.RedirectURL, RegisteredRedirectURL: lado.RegisteredRedirectURL,
		}
	}
	return out
}

// ladoAppInput is the app of a connector request.
func ladoAppInput(app *LadoConnectorAppRequest) *connectors.AppInput {
	if app == nil {
		return nil
	}
	return &connectors.AppInput{
		ClientID: app.ClientID, ClientSecret: app.ClientSecret, ClearSecret: app.ClearSecret,
		Redirect: connectors.RedirectMode(app.Redirect),
	}
}

// ladoCallbackURL is the callback a sign-in of the connector uses: the
// preregistered app's when it has one.
func ladoCallbackURL(current *connectors.Connector, fallback string) string {
	if current.Lado.AppClientID != "" && current.Lado.RedirectURL != "" {
		return current.Lado.RedirectURL
	}
	return fallback
}
