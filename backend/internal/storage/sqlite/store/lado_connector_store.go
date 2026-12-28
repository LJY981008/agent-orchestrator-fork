package store

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/gen"
)

// RecordLadoConnectorChange stores a human-approved connector action, a
// change of a connector's access setting or the approval of a Slack message
// draft (#253): the presence proof that allowed it and its audit event, in
// one transaction. A used nonce returns domain.ErrLadoPresenceReplayed and
// leaves nothing behind. The connector itself lives in mcp-connectors.json,
// which the service writes (or the draft it sends) only after this succeeds.
func (s *Store) RecordLadoConnectorChange(ctx context.Context, proof *domain.LadoPresenceProof, event domain.LadoAuditEvent) error {
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	err := s.inTx(ctx, "record connector change", func(q *gen.Queries) error {
		if err := insertLadoPresenceProofIfAny(ctx, q, proof); err != nil {
			return err
		}
		_, err := appendLadoAuditEventTx(ctx, q, event)
		return err
	})
	return unwrapLadoSentinel(err)
}
