package ladoverify

// LADO fork: the completion verification item (#122,
// docs/LJY-PRD/adr/0016-completion-check.md). A single or integration
// execution whose session has an enforce completion check gets the optional
// completion item after db_changes: it follows the enforce gate
// (domain.LadoCompletionGateOf), so the integration approval waits until a
// check of the newest done passes on a head the PR holds, and an escalated
// check fails the item for a human. A session with only observe checks, a
// run started before enforce and a multi-repository run never get an enforce
// check, so their records keep the items and the hash they had before. When
// the run is no longer enforced, the gate releases it: a passing item stays
// the same pass, anything else passes as completion_released.
//
// The item is never a fix request (fixable): the judge loop tells the worker
// what is missing.

import (
	"context"
	"slices"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// CompletionStore reads the completion checks of an execution.
// *store.Store implements it; a Store without it adds no completion item.
type CompletionStore interface {
	LadoCompletionSettings(ctx context.Context) (domain.LadoCompletionSettings, error)
	LadoCompletionChecksBySession(ctx context.Context, sessionID domain.SessionID) ([]domain.LadoCompletionCheck, error)
	LatestLadoDoneReport(ctx context.Context, sessionID domain.SessionID) (domain.LadoCompletionDone, bool, error)
}

// completionItem computes the head's completion item, false for an
// execution that gets none: no store of checks, a role LADO does not judge
// here, or a session without an enforce check. An input it cannot read
// makes the item wait as verifying.
func (s *Service) completionItem(ctx context.Context, in headInputs) (domain.LadoVerifyItem, bool) {
	cs, ok := s.deps.Store.(CompletionStore)
	if !ok || (in.exec.Role != domain.LadoRoleSingle && in.exec.Role != domain.LadoRoleIntegration) {
		return domain.LadoVerifyItem{}, false
	}
	checks, err := cs.LadoCompletionChecksBySession(ctx, in.exec.SessionID)
	if err != nil {
		s.deps.Log.Warn("LADO could not read the completion checks; the record keeps no completion item", "session", in.exec.SessionID, "err", err)
		return domain.LadoVerifyItem{}, false
	}
	if !slices.ContainsFunc(checks, func(c domain.LadoCompletionCheck) bool { return c.Mode == domain.LadoCompletionEnforce }) {
		return domain.LadoVerifyItem{}, false
	}
	settings, err := cs.LadoCompletionSettings(ctx)
	if err != nil {
		s.deps.Log.Warn("LADO could not read the completion settings; the completion item waits", "session", in.exec.SessionID, "err", err)
		return verifyingItem(domain.LadoVerifyCompletion), true
	}
	done, _, err := cs.LatestLadoDoneReport(ctx, in.exec.SessionID)
	if err != nil {
		s.deps.Log.Warn("LADO could not read the worker's done report; the completion item waits", "session", in.exec.SessionID, "err", err)
		return verifyingItem(domain.LadoVerifyCompletion), true
	}
	// An enforce check is never a multi-repository run's (#64), so the
	// session is enforced by the mode and its start alone.
	enforced := domain.LadoCompletionEnforced(settings, in.exec, false)
	gate := domain.LadoCompletionGateOf(checks, done, enforced, func(heads map[string]string) bool {
		return s.completionHeadHeld(ctx, in, heads)
	})
	item, err := gate.VerifyItem()
	if err != nil {
		s.deps.Log.Warn("LADO could not write the completion item; it waits", "session", in.exec.SessionID, "err", err)
		return verifyingItem(domain.LadoVerifyCompletion), true
	}
	return item, true
}

// completionHeadHeld reports whether the head a passing check read in the
// verified repository is the PR head or one of its ancestors: review fixes
// after the check keep it, a head the PR no longer holds does not.
func (s *Service) completionHeadHeld(ctx context.Context, in headInputs, heads map[string]string) bool {
	checked, ok := heads[strings.Trim(in.prefix, "/")]
	if !ok && len(heads) == 1 {
		for _, sha := range heads {
			checked = sha
		}
	}
	if checked == "" || in.head == "" {
		return false
	}
	if strings.EqualFold(checked, in.head) {
		return true
	}
	held, err := s.deps.Git.IsAncestor(ctx, in.dir, checked, in.head)
	return err == nil && held
}
