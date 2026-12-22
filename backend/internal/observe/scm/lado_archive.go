package scm

import "github.com/aoagents/agent-orchestrator/backend/internal/domain"

// archivesOnPRMerge reports whether a merge may archive the session, which is
// why its merged and closed pull requests stay polled. Lifecycle never archives
// a LADO session on merge (canAutoArchiveOnPRMerge), so polling those again and
// again would only spend requests.
func archivesOnPRMerge(sess domain.SessionRecord) bool {
	return sess.TerminateOnPRMerge && !domain.IsLadoWorkerClientRequestID(sess.ClientRequestID)
}
