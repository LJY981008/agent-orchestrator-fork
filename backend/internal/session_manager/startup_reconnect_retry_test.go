package sessionmanager

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// reconnectLauncher answers each StartChat of a session with the next scripted
// step, and repeats the last one.
type reconnectLauncher struct {
	recordingLauncher
	mu      sync.Mutex
	steps   map[domain.SessionID][]func(context.Context) error
	started map[domain.SessionID]int
	live    map[domain.SessionID]bool
	running int
	maxRun  int
}

func (l *reconnectLauncher) StartChat(ctx context.Context, cfg ChatStart) (ChatStarted, error) {
	l.mu.Lock()
	steps := l.steps[cfg.SessionID]
	step := steps[min(l.started[cfg.SessionID], len(steps)-1)]
	l.started[cfg.SessionID]++
	l.running++
	l.maxRun = max(l.maxRun, l.running)
	l.mu.Unlock()
	err := step(ctx)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.running--
	if !cfg.ReconnectOnly {
		err = errors.New("retry launched a new provider")
	}
	if err == nil {
		l.live[cfg.SessionID] = true
	}
	return ChatStarted{}, err
}

func (l *reconnectLauncher) HasLiveChatController(id domain.SessionID) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.live[id]
}

func (l *reconnectLauncher) starts(id domain.SessionID) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.started[id]
}

func reconnectTimesOut(ctx context.Context) error {
	<-ctx.Done()
	return fmt.Errorf("%w: load live conversation before reconnect: %w", ports.ErrChatRecoveryInconclusive, ctx.Err())
}

func reconnectInconclusive(context.Context) error { return ports.ErrChatRecoveryInconclusive }
func reconnectWorks(context.Context) error        { return nil }

// hookedGate runs before each attempt takes the session's operation gate.
type hookedGate struct {
	recordingWorkGate
	restore func(attempt int) error
	calls   int
}

func (g *hookedGate) AuthorizeRestore(context.Context, domain.SessionID) error {
	g.calls++
	if g.restore == nil {
		return nil
	}
	return g.restore(g.calls)
}

type reconnectFixture struct {
	*Manager
	st       *fakeStore
	launcher *reconnectLauncher
	gate     *hookedGate
	log      *bytes.Buffer
	work     []func()
}

// newReconnectFixture holds the retry loop until runRetries, so a test controls
// what happens between the startup pass and the first retry.
func newReconnectFixture(t *testing.T, steps map[domain.SessionID][]func(context.Context) error) *reconnectFixture {
	t.Helper()
	m, st, _, _ := newLifecycleManager()
	f := &reconnectFixture{Manager: m, st: st, gate: &hookedGate{}, log: &bytes.Buffer{}, launcher: &reconnectLauncher{
		steps: steps, started: map[domain.SessionID]int{}, live: map[domain.SessionID]bool{},
	}}
	m.chat = f.launcher
	m.workGate = f.gate
	m.logger = slog.New(slog.NewTextHandler(f.log, nil))
	m.statusVerificationLimit = 20 * time.Millisecond
	m.startupReconnectDelays = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	m.runBackground = func(work func()) { f.work = append(f.work, work) }
	for id := range steps {
		st.sessions[id] = domain.SessionRecord{
			ID: id, ProjectID: "mer", Kind: domain.KindWorker, Harness: domain.HarnessCodex,
			Mode: domain.SessionModeChat, CreatedAt: time.Unix(50, 0),
			Metadata: domain.SessionMetadata{WorkspacePath: "/ws/" + string(id), Branch: "ao/" + string(id), ProviderConversationID: "thread-" + string(id)},
			Activity: domain.Activity{State: domain.ActivityActive, LastActivityAt: time.Unix(100, 0)},
		}
	}
	return f
}

func (f *reconnectFixture) startup(t *testing.T, ctx context.Context) { //nolint:revive // t first, like the other helpers
	t.Helper()
	if err := f.ReconcileBackground(ctx); err != nil {
		t.Fatal(err)
	}
}

func (f *reconnectFixture) runRetries() {
	for len(f.work) > 0 {
		work := f.work[0]
		f.work = f.work[1:]
		work()
	}
}

func (f *reconnectFixture) requireStatus(t *testing.T, id domain.SessionID, readiness, reason string, retrying bool) {
	t.Helper()
	rec := f.st.sessions[id]
	gotReason, retryAt := f.SessionStatusRecoveryDetail(rec)
	if got := f.SessionStatusReadiness(rec); got != readiness || gotReason != reason || (retryAt != nil) != retrying {
		t.Fatalf("status = %s %q retryAt=%v, want %s %q retrying=%v\n%s", got, gotReason, retryAt, readiness, reason, retrying, f.log)
	}
}

// requireWithdrawn checks the stored retry time, which a session that reads as
// ready would hide.
func (f *reconnectFixture) requireWithdrawn(t *testing.T, id domain.SessionID) {
	t.Helper()
	if at := f.statusRecoveries[id].retryAt; at != nil {
		t.Fatalf("retryAt = %v, want none", at)
	}
}

func TestStartupReconnectRetriesAfterTimeout(t *testing.T) {
	var during string
	f := newReconnectFixture(t, map[domain.SessionID][]func(context.Context) error{"s1": {reconnectTimesOut, nil}})
	f.launcher.steps["s1"][1] = func(context.Context) error {
		rec := f.st.sessions["s1"]
		reason, _ := f.SessionStatusRecoveryDetail(rec)
		during = f.SessionStatusReadiness(rec) + " " + reason
		return nil
	}
	f.startup(t, context.Background())
	f.requireStatus(t, "s1", "unavailable", "timeout", true)
	f.runRetries()
	f.requireStatus(t, "s1", "ready", "", false)
	if during != "checking timeout" {
		t.Fatalf("during the retry = %q, want checking with the last reason", during)
	}
	if got := f.launcher.starts("s1"); got != 2 {
		t.Fatalf("StartChat calls = %d, want 2", got)
	}
}

func TestStartupReconnectGivesUpAfterThreeRetries(t *testing.T) {
	f := newReconnectFixture(t, map[domain.SessionID][]func(context.Context) error{"s1": {reconnectTimesOut}})
	f.startup(t, context.Background())
	before := f.StatusRecoveryRevision()
	f.runRetries()
	if got := f.launcher.starts("s1"); got != 4 {
		t.Fatalf("StartChat calls = %d, want the startup pass and 3 retries", got)
	}
	f.requireStatus(t, "s1", "unavailable", "timeout", false)
	if f.StatusRecoveryRevision() == before {
		t.Fatal("retries did not move the recovery revision")
	}
	if !strings.Contains(f.log.String(), `level=ERROR msg="reconcile: reconnect retries gave up" sessionID=s1 attempts=3 reason=timeout`) {
		t.Fatalf("no give-up log:\n%s", f.log)
	}
	if got := strings.Count(f.log.String(), `level=WARN msg="reconcile: reconnect retry failed"`); got != 3 {
		t.Fatalf("failed retry logs = %d, want 3:\n%s", got, f.log)
	}
}

func TestStartupReconnectOnlyRetriesUncertainChatFailures(t *testing.T) {
	redacted := func(ctx context.Context) error {
		<-ctx.Done()
		return errors.New("redacted")
	}
	failed := func(context.Context) error { return errors.New("provider rejected the conversation") }
	for name, tc := range map[string]struct {
		step   func(context.Context) error
		reason string
		retry  bool
	}{
		"timeout":               {reconnectTimesOut, "timeout", true},
		"timeout, chain broken": {redacted, "timeout", true},
		"inconclusive":          {reconnectInconclusive, "inconclusive", true},
		"other failure":         {failed, "failed", false},
		"resume in progress":    {func(context.Context) error { return ErrResumeInProgress }, "failed", false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newReconnectFixture(t, map[domain.SessionID][]func(context.Context) error{"s1": {tc.step}})
			if tc.reason != "timeout" {
				// A stalled test machine must not turn another reason into a timeout.
				f.statusVerificationLimit = time.Minute
			}
			f.startup(t, context.Background())
			f.requireStatus(t, "s1", "unavailable", tc.reason, tc.retry)
			if (len(f.work) == 1) != tc.retry {
				t.Fatalf("retry loops = %d, want retry %v", len(f.work), tc.retry)
			}
		})
	}
	t.Run("host not running", func(t *testing.T) {
		f := newReconnectFixture(t, map[domain.SessionID][]func(context.Context) error{
			"s1": {func(context.Context) error { return ports.ErrChatHostNotRunning }},
		})
		f.startup(t, context.Background())
		f.requireStatus(t, "s1", "ready", "", false)
		if len(f.work) != 0 || f.st.sessions["s1"].Activity.State != domain.ActivityExited {
			t.Fatal("a missing host must settle as exited without a retry")
		}
	})
	t.Run("daemon stopping", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		f := newReconnectFixture(t, map[domain.SessionID][]func(context.Context) error{
			"s1": {func(context.Context) error { cancel(); return ports.ErrChatRecoveryInconclusive }},
		})
		_ = f.ReconcileBackground(ctx)
		if len(f.work) != 0 {
			t.Fatal("a stopping daemon scheduled a retry")
		}
	})
	t.Run("TUI probe", func(t *testing.T) {
		f := newReconnectFixture(t, map[domain.SessionID][]func(context.Context) error{"s1": {reconnectWorks}})
		rec := f.st.sessions["s1"]
		rec.Mode = domain.SessionModeTUI
		rec.Metadata.RuntimeHandleID = "h1"
		f.st.sessions["s1"] = rec
		f.runtime.(*fakeRuntime).aliveErr = context.DeadlineExceeded
		f.startup(t, context.Background())
		f.requireStatus(t, "s1", "unavailable", "timeout", false)
	})
}

func TestStartupReconnectLeavesChangedSessionsAlone(t *testing.T) {
	change := func(mutate func(*domain.SessionRecord)) func(*reconnectFixture) {
		return func(f *reconnectFixture) {
			rec := f.st.sessions["s1"]
			mutate(&rec)
			f.st.sessions["s1"] = rec
		}
	}
	changes := map[string]func(*reconnectFixture){
		"reconnected by the user": func(f *reconnectFixture) {
			f.launcher.live["s1"] = true
			f.finishStatusRecovery(context.Background(), f.st.sessions["s1"], nil, "")
		},
		"reconnected, then stopped": func(f *reconnectFixture) {
			f.finishStatusRecovery(context.Background(), f.st.sessions["s1"], nil, "")
		},
		"terminated":   change(func(r *domain.SessionRecord) { r.IsTerminated = true }),
		"hibernated":   change(func(r *domain.SessionRecord) { at := time.Unix(200, 0); r.HibernatedAt = &at }),
		"exited":       change(func(r *domain.SessionRecord) { r.Activity.State = domain.ActivityExited }),
		"provisioning": change(func(r *domain.SessionRecord) { r.ProvisionState = domain.SessionProvisionProvisioning }),
		"not chat":     change(func(r *domain.SessionRecord) { r.Mode = domain.SessionModeTUI }),
		"recreated":    change(func(r *domain.SessionRecord) { r.CreatedAt = time.Unix(300, 0) }),
		"other owner":  change(func(r *domain.SessionRecord) { r.Metadata.ControllerGeneration = "gen-2" }),
		"gone":         func(f *reconnectFixture) { delete(f.st.sessions, "s1") },
	}
	for name, mutate := range changes {
		// The change lands either while the loop waits or just before it takes
		// the operation gate.
		for _, when := range []string{"waiting", "before the gate"} {
			t.Run(name+", "+when, func(t *testing.T) {
				f := newReconnectFixture(t, map[domain.SessionID][]func(context.Context) error{"s1": {reconnectTimesOut, reconnectWorks}})
				f.startup(t, context.Background())
				if when == "waiting" {
					mutate(f)
				} else {
					f.gate.restore = func(int) error { mutate(f); return nil }
				}
				f.runRetries()
				if got := f.launcher.starts("s1"); got != 1 {
					t.Fatalf("StartChat calls = %d, want only the startup pass", got)
				}
				if name != "exited" && f.st.sessions["s1"].Activity.State == domain.ActivityExited {
					t.Fatal("a dropped session was reported exited")
				}
				f.requireWithdrawn(t, "s1")
				if f.SessionMutationInProgress("s1") {
					t.Fatal("the operation gate was not released")
				}
				if strings.Contains(f.log.String(), "gave up") {
					t.Fatalf("a dropped session was logged as given up:\n%s", f.log)
				}
			})
		}
	}
}

func TestStartupReconnectRereadsSessionHibernatedBehindTheGate(t *testing.T) {
	f := newReconnectFixture(t, map[domain.SessionID][]func(context.Context) error{"s1": {reconnectTimesOut, reconnectWorks}})
	f.startup(t, context.Background())
	f.statusVerificationLimit = 10 * time.Second
	if err := f.beginAgentOperation(context.Background(), "s1", agentOperationHibernate); err != nil {
		t.Fatal(err)
	}
	f.gate.restore = func(int) error {
		// Lands while the attempt is already waiting for the hibernation.
		time.AfterFunc(40*time.Millisecond, func() {
			rec := f.st.sessions["s1"]
			at := time.Unix(200, 0)
			rec.HibernatedAt = &at
			f.st.sessions["s1"] = rec
			f.endAgentOperation("s1", agentOperationHibernate)
		})
		return nil
	}
	f.runRetries()
	if got := f.launcher.starts("s1"); got != 1 {
		t.Fatalf("StartChat calls = %d, want only the startup pass", got)
	}
	if f.st.sessions["s1"].Activity.State == domain.ActivityExited {
		t.Fatal("a hibernated session was reported exited")
	}
	f.requireWithdrawn(t, "s1")
}

func TestStartupReconnectSkipsOwnedSessions(t *testing.T) {
	t.Run("then reconnects", func(t *testing.T) {
		f := newReconnectFixture(t, map[domain.SessionID][]func(context.Context) error{"s1": {reconnectTimesOut, reconnectWorks}})
		f.startup(t, context.Background())
		if err := f.beginAgentOperation(context.Background(), "s1", agentOperationSwitch); err != nil {
			t.Fatal(err)
		}
		f.gate.restore = func(attempt int) error {
			if attempt == 2 {
				if got := f.launcher.starts("s1"); got != 1 {
					t.Errorf("a skipped attempt called StartChat: %d", got)
				}
				f.endAgentOperation("s1", agentOperationSwitch)
			}
			return nil
		}
		f.runRetries()
		f.requireStatus(t, "s1", "ready", "", false)
	})
	t.Run("to the last attempt", func(t *testing.T) {
		f := newReconnectFixture(t, map[domain.SessionID][]func(context.Context) error{"s1": {reconnectTimesOut}})
		f.startup(t, context.Background())
		f.gate.restore = func(attempt int) error {
			if attempt < 3 {
				return nil
			}
			return f.beginAgentOperation(context.Background(), "s1", agentOperationSwitch)
		}
		f.runRetries()
		if got := f.launcher.starts("s1"); got != 3 {
			t.Fatalf("StartChat calls = %d, want 3", got)
		}
		f.requireStatus(t, "s1", "unavailable", "timeout", false)
		if !strings.Contains(f.log.String(), `reconnect retries gave up" sessionID=s1 attempts=3 reason=timeout`) {
			t.Fatalf("no give-up log:\n%s", f.log)
		}
	})
}

func TestStartupReconnectDropsExecutionsLadoStopped(t *testing.T) {
	f := newReconnectFixture(t, map[domain.SessionID][]func(context.Context) error{"s1": {reconnectTimesOut, reconnectWorks}})
	f.startup(t, context.Background())
	f.gate.restore = func(int) error {
		return fmt.Errorf("gate: %w", apierr.Conflict("LADO_EXECUTION_FIXED", "stopped", nil))
	}
	f.runRetries()
	if f.gate.calls != 1 || f.launcher.starts("s1") != 1 {
		t.Fatalf("gate calls = %d, StartChat calls = %d; want one refusal and no reconnect", f.gate.calls, f.launcher.starts("s1"))
	}
	f.requireStatus(t, "s1", "unavailable", "timeout", false)
}

func TestStartupReconnectTreatsReadErrorsAsFailedAttempts(t *testing.T) {
	for name, inject := range map[string]func(*reconnectFixture) error{
		"authorize":   func(*reconnectFixture) error { return errors.New("database is locked") },
		"get session": func(f *reconnectFixture) error { f.st.getSessionErr = errors.New("database is locked"); return nil },
	} {
		t.Run(name, func(t *testing.T) {
			f := newReconnectFixture(t, map[domain.SessionID][]func(context.Context) error{"s1": {reconnectTimesOut, reconnectWorks}})
			f.startup(t, context.Background())
			f.gate.restore = func(attempt int) error {
				if attempt == 1 {
					return inject(f)
				}
				f.st.getSessionErr = nil
				f.requireStatus(t, "s1", "unavailable", "timeout", true)
				return nil
			}
			f.runRetries()
			if f.gate.calls != 2 || f.launcher.starts("s1") != 2 {
				t.Fatalf("attempts = %d, StartChat calls = %d", f.gate.calls, f.launcher.starts("s1"))
			}
			f.requireStatus(t, "s1", "ready", "", false)
		})
	}
}

func TestStartupReconnectHeldInputDoesNotBlockOtherSessions(t *testing.T) {
	f := newReconnectFixture(t, map[domain.SessionID][]func(context.Context) error{
		"s1": {reconnectTimesOut, reconnectWorks},
		"s2": {reconnectTimesOut, reconnectWorks},
	})
	f.startup(t, context.Background())
	release, ok := f.AcquireSessionInput("s1")
	if !ok {
		t.Fatal("input lease refused")
	}
	defer release()
	f.runRetries()
	if f.launcher.starts("s1") != 1 {
		t.Fatal("reconnected a session with admitted input")
	}
	f.requireStatus(t, "s1", "unavailable", "timeout", false)
	f.requireStatus(t, "s2", "ready", "", false)
	if f.SessionMutationInProgress("s1") {
		t.Fatal("the operation gate was not released")
	}
}

func TestStartupReconnectRunsOneSessionAtATime(t *testing.T) {
	slow := func(context.Context) error { time.Sleep(5 * time.Millisecond); return nil }
	f := newReconnectFixture(t, map[domain.SessionID][]func(context.Context) error{
		"s1": {reconnectTimesOut, slow}, "s2": {reconnectTimesOut, slow}, "s3": {reconnectTimesOut, slow},
	})
	f.runBackground = nil
	f.startup(t, context.Background())
	if err := f.WaitBackgroundWorkers(t.Context()); err != nil {
		t.Fatal(err)
	}
	if f.launcher.maxRun != 1 {
		t.Fatalf("concurrent StartChat calls = %d, want 1", f.launcher.maxRun)
	}
	for id := range f.st.sessions {
		f.requireStatus(t, id, "ready", "", false)
	}
}

func TestStartupReconnectStopsWithTheDaemon(t *testing.T) {
	f := newReconnectFixture(t, map[domain.SessionID][]func(context.Context) error{"s1": {reconnectTimesOut}})
	f.runBackground = nil
	f.startupReconnectDelays = []time.Duration{time.Hour}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.startup(t, ctx)
	f.requireStatus(t, "s1", "unavailable", "timeout", true)
	cancel()
	waitCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	if err := f.WaitBackgroundWorkers(waitCtx); err != nil {
		t.Fatalf("retry loop outlived the daemon: %v", err)
	}
	f.requireStatus(t, "s1", "unavailable", "timeout", false)
}

// transitioningStore reports an interface transition on the fake store.
type transitioningStore struct {
	*fakeStore
	interfaceTransitionStore
	answer func() (bool, error)
}

func (s *transitioningStore) GetActiveSessionInterfaceTransition(context.Context, domain.SessionID) (domain.SessionInterfaceTransition, bool, error) {
	active, err := s.answer()
	return domain.SessionInterfaceTransition{}, active, err
}

func TestStartupReconnectWaitsForInterfaceTransition(t *testing.T) {
	for name, answer := range map[string]func() (bool, error){
		"active":     func() (bool, error) { return true, nil },
		"read error": func() (bool, error) { return false, errors.New("database is locked") },
	} {
		t.Run(name, func(t *testing.T) {
			f := newReconnectFixture(t, map[domain.SessionID][]func(context.Context) error{"s1": {reconnectTimesOut, reconnectWorks}})
			f.startup(t, context.Background())
			f.store = &transitioningStore{fakeStore: f.st, answer: func() (bool, error) {
				if f.gate.calls == 1 {
					return answer()
				}
				return false, nil
			}}
			f.runRetries()
			if f.gate.calls != 2 || f.launcher.starts("s1") != 2 {
				t.Fatalf("attempts = %d, StartChat calls = %d", f.gate.calls, f.launcher.starts("s1"))
			}
			f.requireStatus(t, "s1", "ready", "", false)
		})
	}
}
