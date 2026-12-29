package sessionmanager

import (
	"context"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// A slow or unavailable provider must not leave the board loading forever.
// This is a verification deadline, not an artificial delay before publication.
const statusVerificationLimit = 30 * time.Second

type statusRecovery struct {
	pending bool
	failed  *domain.SessionRecord
	// reason says why the latest recovery failed. retryAt is when the startup
	// retry (retryStartupChatChecks) will try again; nil means no automatic
	// attempt is coming.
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

// statusRecoveryPending reports a check of the session's agent still under
// way, such as a startup chat reattach retrying in the background: until it
// settles, the record still says what the agent was doing before the launch.
func (m *Manager) statusRecoveryPending(id domain.SessionID) bool {
	m.statusRecoveryMu.RLock()
	defer m.statusRecoveryMu.RUnlock()
	return m.statusRecoveries[id].pending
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

// setStatusRetry records why a session's startup reconnect failed and when
// upstream's retry (retryStartupChatChecks) tries again; nil withdraws the
// time, and an empty reason keeps the one recorded. LADO fork (#109): the Chat
// banner says why a reconnect is retrying and when.
func (m *Manager) setStatusRetry(id domain.SessionID, reason string, at *time.Time) {
	m.statusRecoveryMu.Lock()
	defer m.statusRecoveryMu.Unlock()
	result, found := m.statusRecoveries[id]
	if !found || ((reason == "" || reason == result.reason) && result.retryAt == nil && at == nil) {
		return
	}
	if reason != "" {
		result.reason = reason
	}
	result.retryAt = at
	m.statusRecoveries[id] = result
	m.statusRecoveryRevision++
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

// finishStatusRecovery publishes a recovery's outcome, which settles it: a
// success clears the reason, a failure records it, and either withdraws the
// retry time, as no automatic attempt follows.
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
	m.statusRecoveries[before.ID] = result
	m.statusRecoveryRevision++
	m.statusRecoveryMu.Unlock()
}
