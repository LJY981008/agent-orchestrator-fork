package ladogate

// LADO fork (#143): a person's message to a LADO worker, and a person's answer
// to its approval or input request, must come from the AO desktop app
// (docs/LJY-PRD/TDD.md §6.3, docs/LJY-PRD/adr/0002-human-presence-approval-channel.md).
// Who sent a message is otherwise what the request says of itself, so any
// local process could write as the developer. The app's main process signs
// its window's requests with a key only it and the daemon hold, and the
// daemon keeps what it verified on the request's context
// (ladopresence.DesktopFrom).

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/access"
	"github.com/aoagents/agent-orchestrator/backend/internal/caller"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopresence"
)

// HumanInputAudit records the refusals of a person's input to a worker.
type HumanInputAudit interface {
	AppendLadoAuditEvent(ctx context.Context, ev domain.LadoAuditEvent) (domain.LadoAuditEvent, error)
}

// SetHumanInput turns on the rule that a person's input to a LADO worker
// comes from the desktop app, and audits its refusals. The daemon calls it
// with New; without it a person's input passes as it did before #143.
func (g *Gate) SetHumanInput(audit HumanInputAudit) {
	g.humanInput = audit
}

// AuthorizeAnswer refuses a person's answer to a LADO worker's approval or
// input request that did not come from the desktop app. The Chat service asks
// through an optional method, so the worker gate's port stays as it is.
func (g *Gate) AuthorizeAnswer(ctx context.Context, target domain.SessionID) error {
	return g.authorizeHumanInput(ctx, target, ports.SendOriginHuman, domain.LadoHumanInputAnswer)
}

// authorizeHumanInput decides a message from a person, AO's report relay or
// AO itself, and a person's answer, to target. A person's input needs the
// desktop origin; so does any message of a request whose path names target as
// the session it puts a message into, since such a request says itself who
// wrote it. AO's own messages that no request names target for, such as the
// relay of `ao lado relay`, report relays and nudges, pass. Only a LADO
// worker, as AuthorizeSend reads it, is ruled.
func (g *Gate) authorizeHumanInput(ctx context.Context, target domain.SessionID, origin ports.SendOrigin, input string) error {
	if g.humanInput == nil {
		return nil
	}
	desktop, found := ladopresence.DesktopFrom(ctx)
	if desktop.Verified {
		return nil
	}
	if origin != ports.SendOriginHuman && (desktop.DirectSession == "" || desktop.DirectSession != target) {
		return nil
	}
	rec, worker, err := g.ladoWorker(ctx, target)
	if err != nil || !worker {
		return err
	}
	reason := desktop.Reason
	if !found || reason == "" {
		reason = ladopresence.DesktopMissing
	}
	g.auditHumanInput(ctx, rec, origin, input, reason)
	return apierr.New(apierr.KindForbidden, domain.LadoHumanInputRequiresApp,
		"This worker runs a LADO task: a message or answer to it must come from the AO desktop app. "+
			"An orchestrator relays the developer's instruction with `ao lado relay`.",
		map[string]any{"sessionId": string(target), "input": input, "reason": reason, "origin": string(origin)})
}

// ladoWorker reads whether target is a LADO worker: a session of a project in
// LADO mode that is no orchestrator.
func (g *Gate) ladoWorker(ctx context.Context, target domain.SessionID) (domain.SessionRecord, bool, error) {
	rec, found, err := g.sessions.GetSession(ctx, target)
	if err != nil {
		return domain.SessionRecord{}, false, errors.Errorf("LADO gate: read session %s: %w", target, err)
	}
	if !found || rec.ProjectID == "" || rec.Kind == domain.KindOrchestrator {
		return rec, false, nil
	}
	on, err := g.ladoMode(ctx, rec.ProjectID)
	if err != nil {
		return rec, false, err
	}
	return rec, on, nil
}

// auditHumanInput records a refusal. A failure to record is only logged: the
// refusal stands.
func (g *Gate) auditHumanInput(ctx context.Context, rec domain.SessionRecord, origin ports.SendOrigin, input, reason string) {
	payload, err := json.Marshal(map[string]any{
		"sessionId": string(rec.ID), "projectId": string(rec.ProjectID),
		"input": input, "reason": reason, "origin": string(origin),
		"callerSessionId": caller.From(ctx), "callerKind": access.CallerFrom(ctx).Kind,
	})
	if err == nil {
		_, err = g.humanInput.AppendLadoAuditEvent(context.WithoutCancel(ctx), domain.LadoAuditEvent{
			At: time.Now().UTC(), Actor: "lado", Action: domain.LadoHumanInputAuditRefused,
			SubjectKind: "session", SubjectID: string(rec.ID), Payload: payload,
		})
	}
	if err != nil {
		slog.Default().Warn("LADO could not audit a refused human input", "session", rec.ID, "err", err)
	}
}
