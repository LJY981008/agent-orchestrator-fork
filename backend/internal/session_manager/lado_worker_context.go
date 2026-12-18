package sessionmanager

// LADO fork: the first context of a LADO worker (issue #187). A LADO worker's
// Claude Code launch turns auto memory and the account's claude.ai
// connectors off and carries AO_LADO_SESSION, which the Chat driver reads to
// take tools a worker never uses off its list.

import (
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// applyLadoWorkerContextEnv sets domain.LadoWorkerContextLaunchEnv on a LADO
// worker's env, over the project's values. Any other session loses
// AO_LADO_SESSION only, so a project's own environment cannot set it; the
// other two values are the developer's to set for their own sessions.
func applyLadoWorkerContextEnv(env map[string]string, rec domain.SessionRecord) {
	if env == nil {
		return
	}
	if _, ok := domain.LadoWorkerContextRoleOf(rec.ClientRequestID); !ok {
		deleteProtectedEnv(env, domain.LadoSessionEnv, envKeysCaseInsensitive)
		return
	}
	for key, value := range domain.LadoWorkerContextLaunchEnv() {
		setProtectedEnv(env, key, value, envKeysCaseInsensitive)
	}
}
