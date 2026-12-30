package controllers

// LADO fork (issue #282): the bodies of the send and refund gate routes.

import "time"

// LadoSendPermitIDParam is the permit of a send permit route.
type LadoSendPermitIDParam struct {
	PermitID string `path:"permitId" description:"Send permit ID."`
}

// ListLadoSendPermitsQuery names the project, the session or both whose
// permits are listed; at least one is required.
type ListLadoSendPermitsQuery struct {
	ProjectID string `query:"projectId,omitempty" description:"Project whose sessions' permits to list."`
	SessionID string `query:"sessionId,omitempty" description:"Session whose permits to list."`
}

// LadoSendItem is one message send or refund. kind, via, place, to, toKnown
// and content bind a permit; page and summary are shown only.
type LadoSendItem struct {
	Kind    string `json:"kind" enum:"message,refund"`
	Via     string `json:"via" enum:"browser,tool,command" description:"How it is done: a browser step, an MCP tool or a shell command."`
	Place   string `json:"place" maxLength:"4096" description:"Site host, tool name or command it goes through."`
	Page    string `json:"page,omitempty" maxLength:"4096" description:"Title and address of the page it is done on; shown only."`
	To      string `json:"to,omitempty" maxLength:"4096" description:"Recipient, or for a refund the order or person it goes to."`
	ToKnown bool   `json:"toKnown,omitempty" description:"The gate read to from the recipient field itself."`
	Content string `json:"content" description:"Everything that goes out: the message or the refund's amount and reason."`
	Summary string `json:"summary,omitempty" maxLength:"4096" description:"One line for the card; shown only."`
}

// LadoSendPermitItem is an item of a permit and whether it was used. Every
// field is always sent, so the desktop confirmation can check each one.
type LadoSendPermitItem struct {
	Kind    string `json:"kind" enum:"message,refund"`
	Via     string `json:"via" enum:"browser,tool,command"`
	Place   string `json:"place"`
	Page    string `json:"page"`
	To      string `json:"to"`
	ToKnown bool   `json:"toKnown"`
	Content string `json:"content"`
	Summary string `json:"summary"`
	Used    bool   `json:"used"`
}

// LadoSendPermit is the developer's answer to the sends and refunds of a
// session. An approval names its sha256.
type LadoSendPermit struct {
	ID        string               `json:"id"`
	SessionID string               `json:"sessionId"`
	ProjectID string               `json:"projectId"`
	Source    string               `json:"source" enum:"blocked,declared" description:"blocked: the gate stopped a step; declared: the session asked ahead."`
	Status    string               `json:"status" enum:"pending,approved,used,declined"`
	SHA256    string               `json:"sha256" description:"Hash of the session and the items an approval binds to."`
	Items     []LadoSendPermitItem `json:"items"`
	CreatedAt time.Time            `json:"createdAt"`
}

// LadoSendCheckRequest asks whether the sends and refunds of one tool call
// may run.
type LadoSendCheckRequest struct {
	SessionID string         `json:"sessionId"`
	ToolUseID string         `json:"toolUseId" description:"Tool call ID; the same one gets the same answer again."`
	Items     []LadoSendItem `json:"items" minItems:"1" maxItems:"20"`
}

// LadoSendCheckResponse is the gate's answer for one tool call.
type LadoSendCheckResponse struct {
	Decision string `json:"decision" enum:"allow,ask,declined"`
	PermitID string `json:"permitId"`
	Reason   string `json:"reason" description:"What the agent is told."`
}

// CreateLadoSendPermitRequest declares sends and refunds a session asks the
// developer to allow ahead.
type CreateLadoSendPermitRequest struct {
	SessionID string         `json:"sessionId"`
	Items     []LadoSendItem `json:"items" minItems:"1" maxItems:"20"`
}

// LadoSendPermitEnvelope is the { permit } body of a permit read or decision.
type LadoSendPermitEnvelope struct {
	Permit LadoSendPermit `json:"permit"`
}

// ListLadoSendPermitsResponse is the permits, oldest first.
type ListLadoSendPermitsResponse struct {
	Permits []LadoSendPermit `json:"permits"`
}

// DecideLadoSendPermitRequest answers a permit as shown. An approval needs a
// human-presence proof for send.permit on <permitId>:<sha256>.
type DecideLadoSendPermitRequest struct {
	SHA256 string `json:"sha256" description:"sha256 of the permit as shown; 409 LADO_SEND_PERMIT_CHANGED when it differs."`
}
