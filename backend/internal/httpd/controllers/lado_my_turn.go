package controllers

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apispec"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoturn"
)

// LadoMyTurnService works out task turns and the developer's list.
// *ladoturn.Service implements it.
type LadoMyTurnService interface {
	TaskTurns(ctx context.Context, project domain.ProjectID, tasks []domain.LadoTask) (map[domain.LadoTaskID]domain.LadoTaskTurn, error)
	MyTurn(ctx context.Context) (ladoturn.MyTurn, error)
	Handled(ctx context.Context, in ladoturn.HandledInput) error
}

const (
	ladoMyTurnPath        = "/api/v1/lado/my-turn"
	ladoMyTurnHandledPath = "/api/v1/lado/my-turn/handled"
	maxLadoMyTurnBody     = 4 << 10
)

func (c *LadoController) registerMyTurn(r chi.Router) {
	r.Get("/lado/my-turn", c.getMyTurn)
	r.Post("/lado/my-turn/handled", c.recordMyTurnHandled)
}

func (c *LadoController) getMyTurn(w http.ResponseWriter, r *http.Request) {
	if c.Turns == nil {
		apispec.NotImplemented(w, r, http.MethodGet, ladoMyTurnPath)
		return
	}
	list, err := c.Turns.MyTurn(r.Context())
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoMyTurnResponse(list))
}

func (c *LadoController) recordMyTurnHandled(w http.ResponseWriter, r *http.Request) {
	if c.Turns == nil {
		apispec.NotImplemented(w, r, http.MethodPost, ladoMyTurnHandledPath)
		return
	}
	var req LadoMyTurnHandledRequest
	if !decodeLadoBody(w, r, maxLadoMyTurnBody, &req) {
		return
	}
	err := c.Turns.Handled(r.Context(), ladoturn.HandledInput{
		ProjectID: domain.ProjectID(req.ProjectID),
		Kind:      domain.LadoMyTurnKind(req.Kind),
		Ref:       req.Ref,
		SessionID: domain.SessionID(req.SessionID),
	})
	if err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (c *LadoController) addTaskTurns(ctx context.Context, project domain.ProjectID, tasks []domain.LadoTask, out []LadoTaskResponse) {
	if c.Turns == nil {
		return
	}
	turns, err := c.Turns.TaskTurns(ctx, project, tasks)
	if err != nil {
		return
	}
	for i := range out {
		if turn, ok := turns[domain.LadoTaskID(out[i].ID)]; ok {
			resp := ladoTaskTurnResponse(turn)
			out[i].Turn = &resp
		}
	}
}

func ladoTaskTurnResponse(t domain.LadoTaskTurn) LadoTaskTurnResponse {
	return LadoTaskTurnResponse{Owner: string(t.Owner), Reason: t.Reason, Unblock: string(t.Unblock), Detail: t.Detail}
}

func ladoMyTurnResponse(list ladoturn.MyTurn) LadoMyTurnResponse {
	resp := LadoMyTurnResponse{
		Items:          make([]LadoMyTurnItem, 0, len(list.Items)),
		FailedProjects: make([]LadoMyTurnProjectResponse, 0, len(list.FailedProjects)),
	}
	for _, item := range list.Items {
		row := LadoMyTurnItem{
			ID:                    item.ID(),
			Kind:                  string(item.Kind),
			Ref:                   item.Ref,
			ProjectID:             string(item.ProjectID),
			ProjectName:           item.ProjectName,
			TaskID:                string(item.TaskID),
			SessionID:             string(item.SessionID),
			Issue:                 item.Issue,
			Title:                 item.Title,
			Turn:                  ladoTaskTurnResponse(item.Turn),
			WaitingSince:          item.WaitingSince.UTC(),
			Blocking:              item.Blocking,
			BundleID:              string(item.BundleID),
			OrchestratorSessionID: string(item.OrchestratorSessionID),
		}
		if item.Ask != nil {
			ask := *item.Ask
			ask.Gone = ask.Gone || item.AskGone
			row.Ask = &ladoAskResponses([]domain.LadoAsk{ask})[0]
		}
		resp.Items = append(resp.Items, row)
	}
	for _, p := range list.FailedProjects {
		resp.FailedProjects = append(resp.FailedProjects, LadoMyTurnProjectResponse{ProjectID: string(p.ID), ProjectName: p.Name})
	}
	return resp
}
