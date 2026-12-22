package ladogate

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// AuthorizeTransfer refuses to move a session to another computer when LADO
// started it, or when its project is in LADO mode (#214): the task, its plan,
// rule snapshot and verification stay in this computer's store, so the moved
// session would run without them. A session that does not exist is left to AO.
func (g *Gate) AuthorizeTransfer(ctx context.Context, target domain.SessionID) error {
	rec, found, err := g.sessions.GetSession(ctx, target)
	if err != nil {
		return errors.Errorf("LADO gate: read session %s: %w", target, err)
	}
	if !found {
		return nil
	}
	refused := domain.IsLadoWorkerClientRequestID(rec.ClientRequestID)
	if !refused && rec.ProjectID != "" {
		if refused, err = g.ladoMode(ctx, rec.ProjectID); err != nil {
			return err
		}
	}
	if !refused {
		return nil
	}
	return apierr.Conflict("LADO_SESSION_NOT_MOVABLE",
		"This session belongs to LADO work on this computer: it cannot move to another one, because its task, plan and rules stay here.",
		map[string]any{"sessionId": string(target)})
}
