package controllers

// LADO fork (issue #253): the bodies of the connector access and Slack draft
// routes, and the LADO parts of the connector bodies. The client secret is
// write-only: no response carries it, only whether one is saved.

import "time"

// LadoConnectorIDParam is the connector of a LADO connector route.
type LadoConnectorIDParam struct {
	ConnectorID string `path:"connectorId" description:"Connector ID or key."`
}

// LadoSlackDraftIDParam is the draft of a Slack draft route.
type LadoSlackDraftIDParam struct {
	DraftID string `path:"draftId" description:"Slack draft ID."`
}

// ListLadoSlackDraftsQuery names the session whose drafts are listed.
type ListLadoSlackDraftsQuery struct {
	SessionID string `query:"sessionId" description:"Session that made the drafts."`
}

// LadoConnectorAppRequest is a preregistered app a connector signs in with.
// An empty clientId removes the app, and the connector registers a client
// dynamically again.
type LadoConnectorAppRequest struct {
	ClientID     string `json:"clientId" maxLength:"256" description:"Client ID of the app. Empty removes the app."`
	ClientSecret string `json:"clientSecret,omitempty" maxLength:"512" description:"Client secret of the app, write-only. Empty keeps the saved one for the same client ID."`
	ClearSecret  bool   `json:"clearSecret,omitempty" description:"Remove the saved client secret."`
	Redirect     string `json:"redirect,omitempty" enum:"http,https" description:"Callback scheme on localhost: http (the default) finishes in the browser, https needs the address pasted."`
}

// LadoConnectorAppResponse is the saved app without its secret.
type LadoConnectorAppResponse struct {
	ClientID              string `json:"clientId"`
	SecretSaved           bool   `json:"secretSaved" description:"Whether a client secret is saved. The value never appears."`
	Redirect              string `json:"redirect" enum:"http,https"`
	RedirectURL           string `json:"redirectUrl" description:"Callback address on the daemon's port now."`
	RegisteredRedirectURL string `json:"registeredRedirectUrl,omitempty" description:"Callback address when the app info was saved; it differs from redirectUrl when the daemon's port changed."`
}

// LadoSlackIdentity is the Slack workspace and user a connector is signed in as.
type LadoSlackIdentity struct {
	TeamID    string     `json:"teamId"`
	TeamName  string     `json:"teamName,omitempty"`
	UserID    string     `json:"userId"`
	UserName  string     `json:"userName,omitempty"`
	CheckedAt *time.Time `json:"checkedAt,omitempty"`
}

// LadoConnectorInfo is the LADO part of a connector.
type LadoConnectorInfo struct {
	Receivers string                    `json:"receivers" enum:"orchestrator,all" description:"Sessions that get the connector: orchestrator sessions only, or every session of its projects."`
	Slack     bool                      `json:"slack" description:"Whether the Slack relay policy applies: allowed channels only, and sends wait for approval."`
	App       *LadoConnectorAppResponse `json:"app,omitempty"`
	Identity  *LadoSlackIdentity        `json:"identity,omitempty" description:"Signed-in Slack workspace and user. Absent when not read yet; sends need it."`
}

// LadoSlackChannel is a channel a project may read and send to.
type LadoSlackChannel struct {
	ID   string `json:"id" description:"Slack channel ID, starting with C or G."`
	Name string `json:"name,omitempty" maxLength:"80" description:"Name shown to people; the relay checks the ID only."`
}

// LadoBlockedTool is a tool the server announced that the relay does not
// pass, with its name and argument names as the server sent them.
type LadoBlockedTool struct {
	Name   string   `json:"name"`
	Args   []string `json:"args"`
	Reason string   `json:"reason" enum:"not_in_table,missing_args" description:"not_in_table: the tool table has no such tool; missing_args: the server's input lacks an argument the table expects."`
}

// LadoConnectorAccessResponse is who may use a connector.
type LadoConnectorAccessResponse struct {
	ConnectorID string                        `json:"connectorId"`
	Name        string                        `json:"name"`
	Receivers   string                        `json:"receivers" enum:"orchestrator,all"`
	Slack       bool                          `json:"slack"`
	Identity    *LadoSlackIdentity            `json:"identity,omitempty"`
	Channels    map[string][]LadoSlackChannel `json:"channels" description:"Allowed channels by project ID. A project without any reads and sends nothing."`
	Blocked     []LadoBlockedTool             `json:"blocked" description:"Tools the server announced at the last check that the relay blocks."`
	SHA256      string                        `json:"sha256" description:"Hash of receivers and channels; send it back as baseSha256."`
}

// UpdateLadoConnectorAccessRequest replaces who may use a connector. It
// needs a human-presence proof for connector.access on
// connector=<id>;sha256=<new access>, narrowing included.
type UpdateLadoConnectorAccessRequest struct {
	Receivers  string                        `json:"receivers" enum:"orchestrator,all"`
	Channels   map[string][]LadoSlackChannel `json:"channels,omitempty" description:"Allowed channels by project ID, Slack connectors only."`
	BaseSHA256 string                        `json:"baseSha256" description:"sha256 of the access as read; 409 LADO_CONNECTOR_ACCESS_CHANGED when it changed."`
}

// LadoSlackDraftResponse is a message an orchestrator drafted, as it will
// be sent. text is the whole message, never cut.
type LadoSlackDraftResponse struct {
	ID            string            `json:"id"`
	SessionID     string            `json:"sessionId"`
	ProjectID     string            `json:"projectId"`
	ConnectorID   string            `json:"connectorId"`
	ConnectorName string            `json:"connectorName"`
	Identity      LadoSlackIdentity `json:"identity"`
	Channel       LadoSlackChannel  `json:"channel"`
	Thread        string            `json:"thread,omitempty" description:"Thread timestamp the reply goes to; absent for a new message."`
	Text          string            `json:"text"`
	SHA256        string            `json:"sha256" description:"Hash an approval binds to."`
	State         string            `json:"state" enum:"pending,sending,sent,failed,unknown,declined,expired" description:"unknown: the send may or may not have reached Slack and is not tried again."`
	Detail        string            `json:"detail,omitempty"`
	CreatedAt     time.Time         `json:"createdAt"`
	ExpiresAt     time.Time         `json:"expiresAt"`
	FinishedAt    *time.Time        `json:"finishedAt,omitempty"`
}

// ListLadoSlackDraftsResponse is a session's drafts, oldest first.
type ListLadoSlackDraftsResponse struct {
	Drafts []LadoSlackDraftResponse `json:"drafts"`
}

// LadoSlackDraftEnvelope is the { draft } body of a draft read or decision.
type LadoSlackDraftEnvelope struct {
	Draft LadoSlackDraftResponse `json:"draft"`
}

// ApproveLadoSlackDraftRequest approves a draft as shown. It needs a
// human-presence proof for slack.send on <draftId>:<sha256>.
type ApproveLadoSlackDraftRequest struct {
	SHA256 string `json:"sha256" description:"sha256 of the draft as shown; 409 SLACK_DRAFT_CHANGED when it differs."`
}

// LadoConnectorRedirectsResponse are the callback addresses a Slack app
// registers, on the daemon's port now.
type LadoConnectorRedirectsResponse struct {
	HTTP  string `json:"http"`
	HTTPS string `json:"https"`
}
