package controllers

// LADO fork: the Ask list routes (issue #129,
// docs/LJY-PRD/adr/0019-ask-list.md). The app's Ask tab reads a project's
// open questions of LADO workers and answers them here. An answer goes the
// way the app's composer goes: a needs_input answer reaches the worker as a
// message the developer wrote, a chat request is resolved as the
// conversation routes resolve it. Like the rest of /api/v1/lado, the routes
// serve the loopback listener only; they are no human-presence proof.

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apispec"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoask"
)

// LadoAskService works out and answers the Ask list. *ladoask.Service
// implements it.
type LadoAskService interface {
	List(ctx context.Context, project domain.ProjectID) (ladoask.View, error)
	Counts(ctx context.Context) ([]ladoask.ProjectCount, error)
	Answer(ctx context.Context, in ladoask.AnswerInput) (ladoask.View, error)
	Resolve(ctx context.Context, project domain.ProjectID, session domain.SessionID, key string) (ladoask.View, error)
}

const (
	ladoProjectAsksPath = "/api/v1/lado/projects/{projectId}/asks"
	ladoAskCountsPath   = "/api/v1/lado/asks/counts"
	ladoAskAnswerPath   = "/api/v1/lado/asks/answer"
	ladoAskResolvePath  = "/api/v1/lado/asks/resolve"
	// maxLadoAskBody fits an answer of 4000 characters, every one escaped,
	// and a chat input form.
	maxLadoAskBody = 64 << 10
)

func (c *LadoController) registerAsks(r chi.Router) {
	r.Get("/lado/projects/{projectId}/asks", c.listProjectAsks)
	r.Get("/lado/asks/counts", c.getAskCounts)
	r.Post("/lado/asks/answer", c.answerAsk)
	r.Post("/lado/asks/resolve", c.resolveAsk)
}

func (c *LadoController) listProjectAsks(w http.ResponseWriter, r *http.Request) {
	if c.Asks == nil {
		apispec.NotImplemented(w, r, http.MethodGet, ladoProjectAsksPath)
		return
	}
	view, err := c.Asks.List(r.Context(), ladoProjectID(r))
	c.writeAskView(w, r, view, err)
}

func (c *LadoController) getAskCounts(w http.ResponseWriter, r *http.Request) {
	if c.Asks == nil {
		apispec.NotImplemented(w, r, http.MethodGet, ladoAskCountsPath)
		return
	}
	counts, err := c.Asks.Counts(r.Context())
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	resp := LadoAskCountsResponse{Projects: make([]LadoAskProjectCountResponse, 0, len(counts))}
	for _, count := range counts {
		resp.Projects = append(resp.Projects, LadoAskProjectCountResponse{ProjectID: string(count.ProjectID), Open: count.Open, NonBlocking: count.NonBlocking})
	}
	envelope.WriteJSON(w, http.StatusOK, resp)
}

func (c *LadoController) answerAsk(w http.ResponseWriter, r *http.Request) {
	if c.Asks == nil {
		apispec.NotImplemented(w, r, http.MethodPost, ladoAskAnswerPath)
		return
	}
	var req AnswerLadoAskRequest
	if !decodeLadoBody(w, r, maxLadoAskBody, &req) {
		return
	}
	view, err := c.Asks.Answer(r.Context(), ladoask.AnswerInput{
		ProjectID:  domain.ProjectID(req.ProjectID),
		SessionID:  domain.SessionID(req.SessionID),
		Key:        req.Key,
		Text:       req.Text,
		DecisionID: req.DecisionID,
		Action:     req.Action,
		Content:    req.Content,
	})
	c.writeAskView(w, r, view, err)
}

func (c *LadoController) resolveAsk(w http.ResponseWriter, r *http.Request) {
	if c.Asks == nil {
		apispec.NotImplemented(w, r, http.MethodPost, ladoAskResolvePath)
		return
	}
	var req ResolveLadoAskRequest
	if !decodeLadoBody(w, r, maxLadoAskBody, &req) {
		return
	}
	view, err := c.Asks.Resolve(r.Context(), domain.ProjectID(req.ProjectID), domain.SessionID(req.SessionID), req.Key)
	c.writeAskView(w, r, view, err)
}

// writeAskView answers with a project's Ask list, or with err. An answer
// that did not reach the worker is a bad gateway, which the apierr.Kind
// vocabulary cannot express, so it is written here; every other error goes
// through the standard mapping (400 invalid, 404 not open, 409 worker gone).
func (c *LadoController) writeAskView(w http.ResponseWriter, r *http.Request, view ladoask.View, err error) {
	if err != nil {
		var apiErr *apierr.Error
		if errors.As(err, &apiErr) && apiErr.Code == domain.LadoAskDeliveryFailed {
			envelope.CaptureError(r, err)
			envelope.WriteAPIError(w, r, http.StatusBadGateway, "bad_gateway", apiErr.Code, apiErr.Message, apiErr.Details)
			return
		}
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoAskListResponse(view))
}

func ladoAskListResponse(v ladoask.View) LadoAskListResponse {
	resp := LadoAskListResponse{
		ProjectID:   string(v.ProjectID),
		LadoMode:    v.LadoMode,
		Workers:     make([]LadoAskWorkerResponse, 0, len(v.Workers)),
		Open:        ladoAskResponses(v.Open),
		Gone:        ladoAskResponses(v.Gone),
		NonBlocking: ladoAskResponses(v.NonBlocking),
		Resolved:    make([]LadoAskClosedResponse, 0, len(v.Resolved)),
	}
	for _, worker := range v.Workers {
		resp.Workers = append(resp.Workers, LadoAskWorkerResponse{
			SessionID:    string(worker.SessionID),
			DisplayName:  worker.DisplayName,
			Harness:      string(worker.Harness),
			Activity:     string(worker.Activity),
			IsTerminated: worker.IsTerminated,
			Live:         worker.Live,
			CreatedAt:    worker.CreatedAt.UTC(),
			UpdatedAt:    worker.UpdatedAt.UTC(),
			TaskID:       string(worker.TaskID),
			Issue:        worker.Issue,
		})
	}
	for _, closed := range v.Resolved {
		resp.Resolved = append(resp.Resolved, LadoAskClosedResponse{
			SessionID: string(closed.SessionID),
			Key:       closed.Key,
			Kind:      string(closed.Kind),
			TaskID:    string(closed.TaskID),
			Issue:     closed.Issue,
			Question:  closed.Question,
			Outcome:   string(closed.Outcome),
			Answer:    closed.Answer,
			By:        string(closed.By),
			At:        closed.At.UTC(),
		})
	}
	return resp
}

func ladoAskResponses(asks []domain.LadoAsk) []LadoAskResponse {
	out := make([]LadoAskResponse, 0, len(asks))
	for _, a := range asks {
		out = append(out, LadoAskResponse{
			Key:            a.Key,
			Kind:           string(a.Kind),
			ProjectID:      string(a.ProjectID),
			SessionID:      string(a.SessionID),
			TaskID:         string(a.TaskID),
			Issue:          a.Issue,
			Question:       a.Question,
			Recommendation: ladoAskRecommendation(a),
			RepeatCount:    a.RepeatCount,
			FirstAskedAt:   a.FirstAskedAt.UTC(),
			LastAskedAt:    a.LastAskedAt.UTC(),
			RequestID:      a.RequestID,
			Activity:       ladoAskActivityResponse(a.Activity),
			Gone:           a.Gone,
		})
	}
	return out
}

// ladoAskRecommendation is the recommendation of a question the worker wrote;
// a chat request has none.
func ladoAskRecommendation(a domain.LadoAsk) string {
	if a.Kind != domain.LadoAskNeedsInput && a.Kind != domain.LadoAskReportQuestion {
		return ""
	}
	return domain.LadoAskRecommendation(a.Question)
}

// ladoAskActivityResponse carries a chat request's activity with the fields
// the conversation timeline gives it, so the app renders it with the same
// approval and input components.
func ladoAskActivityResponse(activity *domain.ConversationActivity) *ConversationActivityResponse {
	if activity == nil {
		return nil
	}
	return &ConversationActivityResponse{
		Kind:           "activity",
		ID:             activity.ID,
		TurnID:         activity.TurnID,
		Sequence:       activity.Sequence,
		Revision:       activity.Revision,
		ActivityKind:   string(activity.Kind),
		Status:         string(activity.Status),
		Summary:        activity.Summary,
		Detail:         activityDetailPayload(*activity),
		RequestID:      activity.RequestID,
		ProviderItemID: activity.ProviderItemID,
		CreatedAt:      activity.CreatedAt.UTC().Format(time.RFC3339),
	}
}
