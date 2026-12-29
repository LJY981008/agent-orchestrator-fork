package sessionmanager

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// ladoBackgroundTaskIDPrefix starts the ID of the synthetic record a LADO
// background call runs under (issue #125). No session has that ID.
const ladoBackgroundTaskIDPrefix = "lado-rules-"

// RunLadoBackgroundTask executes one short-lived model call for LADO with
// harness and model, on behalf of a project rather than a session (issue
// #125, the rule proposals). It reuses upstream's background path as is:
// the harness use count, Codex admission, a throwaway workspace, the
// session env removed, and on the chat side a read-only, networkless,
// tool-less, ephemeral call at the lowest effort. The record it runs under
// is synthetic and never stored; its ID starts with ladoBackgroundTaskIDPrefix
// so the session-scoped usage recording skips it.
func (m *Manager) RunLadoBackgroundTask(
	ctx context.Context,
	harness domain.AgentHarness,
	model string,
	projectID domain.ProjectID,
	systemPrompt, prompt string,
) (string, error) {
	runner, ok := m.chat.(chatBackgroundTaskRunner)
	if !ok {
		return "", ports.ErrChatUnsupported
	}
	rec := domain.SessionRecord{
		ID:        domain.SessionID(ladoBackgroundTaskIDPrefix + uuid.NewString()),
		Harness:   harness,
		ProjectID: projectID,
	}
	rec.Metadata.Model = model
	rec.Metadata.Effort = ""
	return m.runRecordBackgroundTask(ctx, rec, systemPrompt, prompt, nil, runner.RunBackgroundTask)
}

// isLadoBackgroundTaskID reports whether id is the synthetic record of a
// LADO background call, which upstream's session-scoped usage recording
// cannot find and must skip.
func isLadoBackgroundTaskID(id domain.SessionID) bool {
	return strings.HasPrefix(string(id), ladoBackgroundTaskIDPrefix)
}
