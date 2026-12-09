package sessionmanager

import (
	"context"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// LADO fork (#109): the Chat banner says why a startup reconnect is retrying
// and when. Upstream's retry (retryStartupChatChecks) replaced the fork's
// loop; it still publishes the reason and the next attempt's time, and
// withdraws the time once no attempt is coming.
func TestStartupChatRetryPublishesItsReasonAndTime(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m, st, _, _ := newLifecycleManager()
	launcher := &flakyStartupLauncher{failures: -1, err: ports.ErrChatRecoveryInconclusive}
	m.chat = launcher
	m.startupChatRetryDelays = []time.Duration{time.Hour}
	rec := startupChatRecord()
	st.sessions[rec.ID] = rec
	before := time.Now()
	if err := m.ReconcileBackground(ctx); err != nil {
		t.Fatal(err)
	}
	var reason string
	var retryAt *time.Time
	waitFor(t, "the retry time", func() bool {
		reason, retryAt = m.SessionStatusRecoveryDetail(st.sessions[rec.ID])
		return retryAt != nil
	})
	if reason != domain.StatusReadinessReasonInconclusive {
		t.Fatalf("reason while a retry is pending = %q, want %q", reason, domain.StatusReadinessReasonInconclusive)
	}
	if retryAt.Before(before.Add(59*time.Minute)) || retryAt.After(time.Now().Add(time.Hour)) {
		t.Fatalf("retry at %v, want an hour after the failed attempt", retryAt)
	}
}

func TestStartupChatRetryThatGivesUpKeepsItsReasonWithoutATime(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m, st, _, _ := newLifecycleManager()
	launcher := &flakyStartupLauncher{failures: -1, err: ports.ErrChatRecoveryInconclusive}
	m.chat = launcher
	m.startupChatRetryDelays = []time.Duration{time.Millisecond}
	rec := startupChatRecord()
	st.sessions[rec.ID] = rec
	if err := m.ReconcileBackground(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "unavailable readiness", func() bool { return m.SessionStatusReadiness(st.sessions[rec.ID]) == "unavailable" })
	reason, retryAt := m.SessionStatusRecoveryDetail(st.sessions[rec.ID])
	if reason != domain.StatusReadinessReasonInconclusive || retryAt != nil {
		t.Fatalf("detail after the last retry = %q, %v; want %q and no retry time", reason, retryAt, domain.StatusReadinessReasonInconclusive)
	}
}
