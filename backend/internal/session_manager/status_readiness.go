package sessionmanager

import (
	"context"
	"errors"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// A slow or unavailable provider must not leave the board loading forever.
// This is a verification deadline, not an artificial delay before publication.
const statusVerificationLimit = 30 * time.Second

type statusRecovery struct {
	pending bool
	failed  *domain.SessionRecord
	// reason says why the latest recovery failed. retryAt is when the startup
	// reconnect loop will try again; nil means no automatic attempt is coming.
	reason  string
	retryAt *time.Time
}

// statusRecoveryReason classifies a failed recovery. recoveryCtx is consulted as
// well as the error because redaction can replace the error's wrap chain.
func statusRecoveryReason(recoveryCtx context.Context, err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.DeadlineExceeded), errors.Is(recoveryCtx.Err(), context.DeadlineExceeded):
		return domain.StatusReadinessReasonTimeout
	case errors.Is(err, ports.ErrChatRecoveryInconclusive):
		return domain.StatusReadinessReasonInconclusive
	default:
		return domain.StatusReadinessReasonFailed
	}
}

// StatusRecoveryRevision fences API snapshots read concurrently with recovery.
func (m *Manager) StatusRecoveryRevision() uint64 {
	m.statusRecoveryMu.RLock()
	defer m.statusRecoveryMu.RUnlock()
	return m.statusRecoveryRevision
}

// SessionStatusReadiness describes this daemon's recovery observation. It is
// deliberately not durable: a new daemon must verify the sessions again.
func (m *Manager) SessionStatusReadiness(rec domain.SessionRecord) string {
	if rec.NeedsImportResume() {
		return "ready"
	}
	m.statusRecoveryMu.RLock()
	defer m.statusRecoveryMu.RUnlock()
	result, found := m.statusRecoveries[rec.ID]
	if found {
		// A deadline cancels the recovery context, but the dependency must return
		// before another attempt can safely own this session. Keep the UI checking
		// until the operation gate has actually been released.
		if result.pending {
			return "checking"
		}
		if result.failed != nil && !rec.IsTerminated && rec.Activity.State != domain.ActivityExited &&
			rec.ControllerOwner() == result.failed.ControllerOwner() && rec.Activity == result.failed.Activity {
			return "unavailable"
		}
		return "ready"
	}
	select {
	case <-m.startupBackgroundReconcileDone:
		if m.statusRecoveryFailed {
			return "unavailable"
		}
		return "ready"
	default:
	}
	return "checking"
}

// SessionStatusRecoveryDetail explains a session that is not ready: why its
// latest recovery failed and when startup will retry it, if it will.
func (m *Manager) SessionStatusRecoveryDetail(rec domain.SessionRecord) (reason string, retryAt *time.Time) {
	if m.SessionStatusReadiness(rec) == "ready" {
		return "", nil
	}
	m.statusRecoveryMu.RLock()
	defer m.statusRecoveryMu.RUnlock()
	result := m.statusRecoveries[rec.ID]
	if result.retryAt != nil {
		at := *result.retryAt
		retryAt = &at
	}
	return result.reason, retryAt
}

// beginStatusRecovery keeps the previous reason and retry time, so the UI can
// still say what went wrong while the new attempt runs.
func (m *Manager) beginStatusRecovery(id domain.SessionID) {
	m.statusRecoveryMu.Lock()
	defer m.statusRecoveryMu.Unlock()
	result := m.statusRecoveries[id]
	result.pending = true
	m.statusRecoveries[id] = result
	m.statusRecoveryRevision++
}

// setStatusRetryAt records when startup will retry a session; nil withdraws it.
func (m *Manager) setStatusRetryAt(id domain.SessionID, at *time.Time) {
	m.statusRecoveryMu.Lock()
	defer m.statusRecoveryMu.Unlock()
	result, found := m.statusRecoveries[id]
	if !found || (result.retryAt == nil && at == nil) {
		return
	}
	result.retryAt = at
	m.statusRecoveries[id] = result
	m.statusRecoveryRevision++
}

// failedStatusRecovery returns the record the latest recovery failed on, and
// why. It returns nil when the session has recovered since.
func (m *Manager) failedStatusRecovery(id domain.SessionID) (*domain.SessionRecord, string) {
	m.statusRecoveryMu.RLock()
	defer m.statusRecoveryMu.RUnlock()
	result := m.statusRecoveries[id]
	return result.failed, result.reason
}

// markFreshSessionStatusReady keeps a session created by this daemon outside
// the startup snapshot's failure state. A concurrent startup recovery remains
// authoritative once it has already claimed the same session.
func (m *Manager) markFreshSessionStatusReady(id domain.SessionID) {
	m.statusRecoveryMu.Lock()
	defer m.statusRecoveryMu.Unlock()
	select {
	case <-m.startupBackgroundReconcileDone:
		// After a successful startup, an untracked session already reads as ready;
		// avoid turning ordinary spawns into recovery-revision changes.
		if !m.statusRecoveryFailed {
			return
		}
	default:
	}
	if result, found := m.statusRecoveries[id]; found && result.pending {
		return
	}
	m.statusRecoveries[id] = statusRecovery{}
	m.statusRecoveryRevision++
}

// finishStatusRecovery publishes a recovery's outcome. A success clears the
// reason and retry time; a failure replaces only the reason, because the retry
// loop owns the retry time.
func (m *Manager) finishStatusRecovery(ctx context.Context, before domain.SessionRecord, recoveryErr error, reason string) {
	result := statusRecovery{}
	if recoveryErr != nil {
		current, found, err := m.store.GetSession(ctx, before.ID)
		if err == nil && found {
			before = current
		}
		result.failed = &before
		result.reason = reason
	}
	m.statusRecoveryMu.Lock()
	if recoveryErr != nil {
		result.retryAt = m.statusRecoveries[before.ID].retryAt
	}
	m.statusRecoveries[before.ID] = result
	m.statusRecoveryRevision++
	m.statusRecoveryMu.Unlock()
}
