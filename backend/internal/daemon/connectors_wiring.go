package daemon

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/connectors"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
)

type connectorStore interface {
	GetSession(ctx context.Context, id domain.SessionID) (domain.SessionRecord, bool, error)
	ListProjects(ctx context.Context) ([]domain.ProjectRecord, error)
}

type connectorSessions interface {
	SetSessionConnectors(servers func(context.Context, sessionmanager.SessionConnectorsInput) []ports.ChatMCPServerConfig)
}

func wireConnectors(svc *connectors.Service, store connectorStore, sessions connectorSessions) {
	svc.SetSessionLookup(func(ctx context.Context, sessionID string) (string, bool) {
		rec, ok, err := store.GetSession(ctx, domain.SessionID(sessionID))
		if err != nil {
			return connectors.AnyProject, true
		}
		return string(rec.ProjectID), ok && !rec.IsTerminated
	})
	wireLadoConnectorSessionKind(svc, store)
	svc.SetImportProjects(func(ctx context.Context) []connectors.ImportProject {
		projects, err := store.ListProjects(ctx)
		if err != nil {
			return nil
		}
		out := make([]connectors.ImportProject, 0, len(projects))
		for _, project := range projects {
			if project.ArchivedAt.IsZero() {
				out = append(out, connectors.ImportProject{ID: project.ID, Path: project.Path})
			}
		}
		return out
	})
	sessions.SetSessionConnectors(func(ctx context.Context, in sessionmanager.SessionConnectorsInput) []ports.ChatMCPServerConfig {
		return svc.ForSession(ctx, connectors.SessionInput{
			SessionID: in.SessionID, ProjectID: string(in.ProjectID),
			Native: func() map[string]bool { return connectors.NativeNames(ctx, in.Harness, in.Workspace, in.Env) },
		})
	})
}

// errNoConnectorSession is the answer for a session that has no row.
var errNoConnectorSession = errors.New("the session does not exist")

// wireLadoConnectorSessionKind tells the connector relay whether a session is
// an orchestrator (LADO fork, #253). Unlike the project lookup above it
// closes on an error: a session whose kind cannot be read does not get a
// connector of the orchestrator only.
func wireLadoConnectorSessionKind(svc *connectors.Service, store connectorStore) {
	svc.SetLadoSessionKind(func(ctx context.Context, sessionID string) (bool, error) {
		rec, ok, err := store.GetSession(ctx, domain.SessionID(sessionID))
		if err != nil {
			return false, err
		}
		if !ok {
			return false, errNoConnectorSession
		}
		return rec.Kind == domain.KindOrchestrator, nil
	})
}
