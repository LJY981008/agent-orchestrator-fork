package sessionmanager

// LADO fork (issue #248): the mark that starts a LADO worker at a lower CPU
// priority. The chat host and `ao agent-process supervise` read
// domain.LadoLowPriorityEnv, lower their own priority before they start the
// agent (internal/ladopriority) and remove the mark, so the agent and the
// builds and tests it runs inherit the priority without the mark.

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// LadoLowPrioritySource reports whether LADO's workers start at a lower CPU
// priority (domain.LadoDispatchSettings.LowerWorkerPriority). An error
// leaves the worker at the normal priority.
type LadoLowPrioritySource func(ctx context.Context) (bool, error)

// SetLadoLowPriority installs the source of the worker priority setting. The
// daemon calls it before anything can spawn; nil starts every session at the
// normal priority.
func (m *Manager) SetLadoLowPriority(src LadoLowPrioritySource) {
	m.ladoLowPriority = src
}

// applyLadoLowPriorityEnv marks env when id is a session LADO started
// (domain.IsLadoWorkerClientRequestID: plan, execution, part, merge,
// integration, part review, completion check, gardener and self-watch
// sessions) and the setting is on. The mark is removed first, so a project's
// or the daemon's environment can never set it: an orchestrator, an
// automation and a person's session start without it. A record or setting
// that cannot be read leaves the worker unmarked; the start goes on.
func (m *Manager) applyLadoLowPriorityEnv(ctx context.Context, id domain.SessionID, env map[string]string) {
	if env == nil {
		return
	}
	deleteProtectedEnv(env, domain.LadoLowPriorityEnv, envKeysCaseInsensitive)
	if m.ladoLowPriority == nil {
		return
	}
	rec, err := m.getRecord(ctx, id)
	if err != nil {
		m.logger.Warn("LADO could not read a session to set its CPU priority; it starts at the normal priority",
			"sessionID", id, "err", err)
		return
	}
	if !domain.IsLadoWorkerClientRequestID(rec.ClientRequestID) {
		return
	}
	on, err := m.ladoLowPriority(ctx)
	if err != nil {
		m.logger.Warn("LADO could not read the worker priority setting; the worker starts at the normal priority",
			"sessionID", id, "err", err)
		return
	}
	if on {
		setProtectedEnv(env, domain.LadoLowPriorityEnv, domain.LadoLowPriorityOn, envKeysCaseInsensitive)
	}
}
