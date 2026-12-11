package sessionmanager

// LADO fork: upstream's skill sharing (#9043, skill_bridge.go) copies the
// user's own skills into a session and points its agent at them. A session
// LADO started runs only the local settings LADO adopted (docs/LJY-PRD/TDD.md
// §9), so the shared skills stay out of it; sessions a person opened and
// orchestrators keep upstream's behavior (docs/LJY-PRD/upstream-overlap.md).

import "github.com/aoagents/agent-orchestrator/backend/internal/domain"

// ladoKeepsSkillsOut reports whether rec is a session LADO started, which
// gets none of the shared skills: no copies, no index and no pointer in its
// instructions.
func ladoKeepsSkillsOut(rec domain.SessionRecord) bool {
	return domain.IsLadoWorkerClientRequestID(rec.ClientRequestID)
}
