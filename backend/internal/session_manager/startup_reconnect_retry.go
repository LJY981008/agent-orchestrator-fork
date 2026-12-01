package sessionmanager

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// LADO fork: startup reconnects a Chat session once. One that ran out of time or
// could not prove its provider's state is tried again later (#109), after the
// startup rush has passed, and at most once per delay.
var startupReconnectDelays = []time.Duration{30 * time.Second, 2 * time.Minute, 5 * time.Minute}

type startupReconnectRetry struct {
	id        domain.SessionID
	createdAt time.Time
	attempts  int
	due       time.Time
	lastErr   error
}

type startupReconnectOutcome int

const (
	// startupReconnectSettled needs no further attempt.
	startupReconnectSettled startupReconnectOutcome = iota
	// startupReconnectDropped is a session this loop must not touch any more.
	startupReconnectDropped
	// startupReconnectSkipped means another operation owned the session.
	startupReconnectSkipped
	startupReconnectFailed
)

// scheduleStartupReconnect admits a failed startup reconnect to the retry loop.
// Only outcomes that may differ later qualify.
func (m *Manager) scheduleStartupReconnect(ctx context.Context, rec domain.SessionRecord, reason string, err error) (startupReconnectRetry, bool) {
	if ctx.Err() != nil || len(m.startupReconnectDelays) == 0 ||
		domain.NormalizeSessionMode(rec.Mode) != domain.SessionModeChat ||
		errors.Is(err, ErrResumeInProgress) || errors.Is(err, ports.ErrChatHostNotRunning) ||
		(reason != domain.StatusReadinessReasonTimeout && reason != domain.StatusReadinessReasonInconclusive) {
		return startupReconnectRetry{}, false
	}
	retry := startupReconnectRetry{id: rec.ID, createdAt: rec.CreatedAt, lastErr: err}
	m.planStartupReconnect(&retry)
	return retry, true
}

// planStartupReconnect sets when the next attempt runs and publishes it.
func (m *Manager) planStartupReconnect(retry *startupReconnectRetry) {
	retry.due = time.Now().Add(m.startupReconnectDelays[retry.attempts])
	at := retry.due.UTC().Round(0)
	m.setStatusRetryAt(retry.id, &at)
}

func (m *Manager) startStartupReconnectRetries(ctx context.Context, retries []startupReconnectRetry) {
	if len(retries) == 0 {
		return
	}
	m.runInBackground(func() { m.runStartupReconnectRetries(ctx, retries) })
}

// runStartupReconnectRetries tries one session at a time until each is settled,
// dropped or out of attempts. Every way out withdraws the session's retry time,
// so the UI never promises an attempt that will not come.
func (m *Manager) runStartupReconnectRetries(ctx context.Context, queue []startupReconnectRetry) {
	defer func() {
		for _, retry := range queue {
			m.setStatusRetryAt(retry.id, nil)
		}
	}()
	for len(queue) > 0 {
		slices.SortStableFunc(queue, func(a, b startupReconnectRetry) int { return a.due.Compare(b.due) })
		if !waitUntil(ctx, queue[0].due) {
			return
		}
		retry := &queue[0]
		retry.attempts++
		outcome, reason, err := m.attemptStartupReconnect(ctx, *retry)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			retry.lastErr = err
		}
		log := m.logger.With("sessionID", retry.id, "attempt", retry.attempts)
		done := true
		switch outcome {
		case startupReconnectSettled:
			log.Info("reconcile: reconnect retry settled the session")
		case startupReconnectDropped:
			log.Info("reconcile: reconnect retry dropped the session", "reason", reason)
		case startupReconnectSkipped:
			log.Info("reconcile: reconnect retry skipped, another operation owns the session")
			done = false
		case startupReconnectFailed:
			log.Warn("reconcile: reconnect retry failed", "reason", reason, "error", err)
			done = false
		}
		if !done && retry.attempts < len(m.startupReconnectDelays) {
			m.planStartupReconnect(retry)
			continue
		}
		if !done {
			_, lastReason := m.failedStatusRecovery(retry.id)
			m.logger.Error("reconcile: reconnect retries gave up", "sessionID", retry.id,
				"attempts", retry.attempts, "reason", lastReason, "error", retry.lastErr)
		}
		m.setStatusRetryAt(retry.id, nil)
		queue = queue[1:]
	}
}

// attemptStartupReconnect takes the session's operation gate before it reads
// anything: a hibernation, kill or manual resume may finish while it waits, and
// only what is true inside the gate decides whether to reconnect.
func (m *Manager) attemptStartupReconnect(ctx context.Context, retry startupReconnectRetry) (startupReconnectOutcome, string, error) {
	gateCtx, cancel := context.WithTimeout(ctx, m.statusVerificationLimit)
	defer cancel()
	failed := func(err error) (startupReconnectOutcome, string, error) {
		return startupReconnectFailed, statusRecoveryReason(gateCtx, err), err
	}
	if err := m.authorizeLadoRestore(gateCtx, retry.id); err != nil {
		// LADO stopped this execution for good. Any other error is a failed read.
		var refusal *apierr.Error
		if errors.As(err, &refusal) && refusal.Code == "LADO_EXECUTION_FIXED" {
			return startupReconnectDropped, refusal.Code, nil
		}
		return failed(err)
	}
	if err := m.beginAgentOperation(gateCtx, retry.id, agentOperationReconcile); err != nil {
		if errors.Is(err, errAgentOperationInProgress) {
			return startupReconnectSkipped, "", nil
		}
		return failed(err)
	}
	var rec domain.SessionRecord
	checked := false
	outcome, reason, err := func() (startupReconnectOutcome, string, error) {
		defer m.endAgentOperation(retry.id, agentOperationReconcile)
		active, err := m.hasActiveInterfaceTransition(gateCtx, retry.id)
		if err != nil {
			return failed(err)
		}
		if active {
			return startupReconnectSkipped, "", nil
		}
		current, found, err := m.store.GetSession(gateCtx, retry.id)
		if err != nil {
			return failed(err)
		}
		if !found {
			return startupReconnectDropped, "session_gone", nil
		}
		rec = current
		if m.chat != nil && m.chat.HasLiveChatController(rec.ID) && startupReconnectStillOwns(rec, retry) {
			m.finishStatusRecovery(ctx, rec, nil, "")
			return startupReconnectSettled, "", nil
		}
		last, _ := m.failedStatusRecovery(rec.ID)
		if last == nil || !startupReconnectStillOwns(rec, retry) || rec.ControllerOwner() != last.ControllerOwner() {
			return startupReconnectDropped, "session_changed", nil
		}
		checked = true
		m.beginStatusRecovery(rec.ID)
		checkCtx, cancel := context.WithTimeout(ctx, m.statusVerificationLimit)
		defer cancel()
		err = m.checkSessionHealth(checkCtx, rec)
		outcome := startupReconnectSettled
		if err != nil {
			outcome = startupReconnectFailed
		}
		return outcome, statusRecoveryReason(checkCtx, err), err
	}()
	// Published after the gate is released: until then a manual retry would be
	// refused, so the UI must keep saying checking.
	if checked {
		m.finishStatusRecovery(ctx, rec, err, reason)
	}
	return outcome, reason, err
}

// startupReconnectStillOwns reports whether rec is still the running Chat
// session the retry was scheduled for.
func startupReconnectStillOwns(rec domain.SessionRecord, retry startupReconnectRetry) bool {
	return rec.CreatedAt.Equal(retry.createdAt) && !rec.IsTerminated && !rec.IsTaskPreparation &&
		rec.HibernatedAt == nil && rec.ProvisionState.WithDefault() == domain.SessionProvisionReady &&
		rec.Activity.State != domain.ActivityExited &&
		domain.NormalizeSessionMode(rec.Mode) == domain.SessionModeChat
}

// waitUntil reports false when ctx ends before due.
func waitUntil(ctx context.Context, due time.Time) bool {
	timer := time.NewTimer(time.Until(due))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return ctx.Err() == nil
	}
}
