package controllers

// LADO fork: the route the hook of a LADO orchestrator asks before a command
// writes to an issue (issue #134). A new comment or an edited title or body
// of an issue whose task has a plan changes the snapshot LADO pinned with the
// plan and keeps the plan from being approved (issue_edited). The task
// service decides; like the rest of /api/v1/lado, the route serves the
// loopback listener only.

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apispec"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

const ladoIssueWriteChecksPath = "/api/v1/lado/issue-write-checks"

func (c *LadoController) registerIssueGuard(r chi.Router) {
	r.Post("/lado/issue-write-checks", c.checkIssueWrite)
}

func (c *LadoController) checkIssueWrite(w http.ResponseWriter, r *http.Request) {
	if c.Tasks == nil {
		apispec.NotImplemented(w, r, "POST", ladoIssueWriteChecksPath)
		return
	}
	var req CheckLadoIssueWriteRequest
	if !decodeLadoBody(w, r, maxLadoSmallBody, &req) {
		return
	}
	in := ladotask.IssueWriteCheck{
		SessionID: domain.SessionID(req.SessionID),
		Provider:  domain.TrackerProvider(req.Provider),
		Repo:      req.Repo,
		Number:    req.Number,
		Action:    req.Action,
	}
	if err := in.Validate(); err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	decision, err := c.Tasks.CheckIssueWrite(r.Context(), in)
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, LadoIssueWriteCheckResponse{
		Blocked:  decision.Blocked,
		TaskID:   string(decision.TaskID),
		Issue:    string(decision.Issue),
		Revision: decision.Revision,
		Message:  decision.Message,
	})
}
