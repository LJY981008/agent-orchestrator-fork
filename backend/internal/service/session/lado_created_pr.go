package session

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// SetLadoReadOnlySessions installs LADO's answer to which sessions run
// read-only (ladogate.ReadOnlySession), read-only automations included.
func (s *Service) SetLadoReadOnlySessions(readOnly func(context.Context, domain.SessionID) bool) {
	s.ladoReadOnlySession = readOnly
}

// ladoClaimsNoPRs reports whether AO must not attach a pull request that a
// command of id printed (LADO fork, #214). A read-only LADO session (a plan
// worker, reviewer, judge, gardener or read-only automation) opens none: what
// it prints is another session's, often the very PR it looks at. Execution
// workers claim as upstream does, and LADO's own claim of reported PRs
// (#71) skips a PR its session already has.
func (s *Service) ladoClaimsNoPRs(ctx context.Context, id domain.SessionID) bool {
	if s.ladoReadOnlySession != nil && s.ladoReadOnlySession(ctx, id) {
		return true
	}
	rec, ok, err := s.store.GetSession(ctx, id)
	return err == nil && ok && domain.IsLadoReadOnlyClientRequestID(rec.ClientRequestID)
}
