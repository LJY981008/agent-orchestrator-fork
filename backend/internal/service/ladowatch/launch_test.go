package ladowatch

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// launchHeldBy is LaunchAccount as the dispatcher reads it: the default
// account's limit and whether a new worker waits on it.
func launchHeldBy(ctx context.Context, svc *Service, harness domain.AgentHarness, now time.Time) (domain.LadoAccountLimit, bool, error) {
	a, err := svc.LaunchAccount(ctx, harness, "", now)
	return a.Limit, a.Limited, err
}

type fakeHandoff struct {
	mu sync.Mutex
	on bool
}

func (f *fakeHandoff) AccountHandoffEnabled(context.Context) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.on
}

// fakeTargets answers next in turn, then id; err fails every pick.
type fakeTargets struct {
	mu       sync.Mutex
	id       string
	next     []string
	err      error
	calls    int
	models   []string
	excludes [][]string
	// block, when set, holds every pick until it is closed or the pick's
	// context ends; entered gets a value as each pick starts.
	block   chan struct{}
	entered chan struct{}
}

func (f *fakeTargets) LaunchTarget(ctx context.Context, harness domain.AgentHarness, model string, exclude []string) (string, error) {
	f.mu.Lock()
	f.calls++
	f.models = append(f.models, model)
	f.excludes = append(f.excludes, slices.Sorted(slices.Values(exclude)))
	block, entered := f.block, f.entered
	f.mu.Unlock()
	if entered != nil {
		entered <- struct{}{}
	}
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return "", f.err
	}
	if len(f.next) > 0 {
		id := f.next[0]
		f.next = f.next[1:]
		return id, nil
	}
	return f.id, nil
}

func (f *fakeTargets) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// withHandoff wires the account move with the setting on and a picker that
// answers id; the default account (the computer's own login) is at its limit.
func (f *fixture) withHandoff(on bool, id string) (*fakeHandoff, *fakeTargets) {
	h, targets := &fakeHandoff{on: on}, &fakeTargets{id: id}
	f.svc.deps.Handoff, f.svc.deps.LaunchTargets = h, targets
	f.store.limits[deviceKey] = domain.LadoAccountLimit{AccountKey: deviceKey, ResetAt: reset, DetectedAt: t0}
	return h, targets
}

func (f *fixture) launch(model string, at time.Time) domain.LadoLaunchAccount {
	f.t.Helper()
	a, err := f.svc.LaunchAccount(context.Background(), domain.HarnessClaudeCode, model, at)
	if err != nil {
		f.t.Fatalf("launch account: %v", err)
	}
	return a
}

func TestLaunchAccountStartsOnAnotherAccountWithRoom(t *testing.T) {
	f := newFixture(t)
	_, targets := f.withHandoff(true, "b")
	// LADO saw c's limit; d's was released and Codex's is another provider's.
	f.store.limits["claude:c"] = domain.LadoAccountLimit{AccountKey: "claude:c", ResetAt: reset}
	f.store.limits["claude:d"] = domain.LadoAccountLimit{AccountKey: "claude:d", ResetAt: reset, ReleasedAt: t0, ReleaseReason: domain.LadoLimitReleaseManual}
	f.store.limits["codex:e"] = domain.LadoAccountLimit{AccountKey: "codex:e", ResetAt: reset}

	a := f.launch("claude-sonnet-5", t0)
	if a.AccountID != "b" || a.Limited || !a.Moved() || a.Limit.AccountKey != deviceKey || !a.Limit.ResetAt.Equal(reset) {
		t.Fatalf("launch account = %+v", a)
	}
	if !slices.Equal(targets.models, []string{"claude-sonnet-5"}) || !slices.Equal(targets.excludes[0], []string{"c", deviceID}) {
		t.Fatalf("picked for %v leaving out %v", targets.models, targets.excludes)
	}
}

func TestLaunchAccountWaitsWithoutAnotherAccount(t *testing.T) {
	f := newFixture(t)
	f.withHandoff(true, "")
	if a := f.launch("claude-sonnet-5", t0); !a.Limited || a.AccountID != "" || a.Limit.AccountKey != deviceKey {
		t.Fatalf("launch account = %+v", a)
	}
}

func TestLaunchAccountWaitsWithTheMoveOff(t *testing.T) {
	f := newFixture(t)
	_, targets := f.withHandoff(false, "b")
	if a := f.launch("claude-sonnet-5", t0); !a.Limited || a.AccountID != "" {
		t.Fatalf("launch account with the move off = %+v", a)
	}
	// Without the setting's reader or the picker the move is off too.
	f.svc.deps.Handoff = nil
	if a := f.launch("claude-sonnet-5", t0); !a.Limited || a.AccountID != "" {
		t.Fatalf("launch account without Handoff = %+v", a)
	}
	f.svc.deps.Handoff, f.svc.deps.LaunchTargets = &fakeHandoff{on: true}, nil
	if a := f.launch("claude-sonnet-5", t0); !a.Limited || a.AccountID != "" {
		t.Fatalf("launch account without LaunchTargets = %+v", a)
	}
	if n := targets.callCount(); n != 0 {
		t.Fatalf("picked %d times with the move off", n)
	}
}

func TestLaunchAccountWithoutALimitPicksNothing(t *testing.T) {
	f := newFixture(t)
	_, targets := f.withHandoff(true, "b")
	delete(f.store.limits, deviceKey)
	if a := f.launch("claude-sonnet-5", t0); a != (domain.LadoLaunchAccount{}) {
		t.Fatalf("launch account = %+v", a)
	}
	// A limit past its reset holds nothing either.
	f.store.limits[deviceKey] = domain.LadoAccountLimit{AccountKey: deviceKey, ResetAt: t0}
	if a := f.launch("claude-sonnet-5", t0); a != (domain.LadoLaunchAccount{}) {
		t.Fatalf("launch account at the reset = %+v", a)
	}
	if n := targets.callCount(); n != 0 {
		t.Fatalf("picked %d times without a limit", n)
	}
}

func TestLaunchAccountWaitsWhenThePickFails(t *testing.T) {
	f := newFixture(t)
	_, targets := f.withHandoff(true, "b")
	targets.err = errors.New("limits unreadable")
	if a := f.launch("claude-sonnet-5", t0); !a.Limited || a.AccountID != "" {
		t.Fatalf("launch account after a failed pick = %+v", a)
	}
	// The failure is remembered for a minute: the provider is not asked again.
	targets.mu.Lock()
	targets.err = nil
	targets.mu.Unlock()
	if a := f.launch("claude-sonnet-5", t0.Add(30*time.Second)); !a.Limited || targets.callCount() != 1 {
		t.Fatalf("launch account within the minute = %+v after %d picks", a, targets.callCount())
	}
	if a := f.launch("claude-sonnet-5", t0.Add(time.Minute)); a.AccountID != "b" || targets.callCount() != 2 {
		t.Fatalf("launch account after the minute = %+v after %d picks", a, targets.callCount())
	}
}

func TestLaunchAccountWaitsWhenThePickTimesOut(t *testing.T) {
	old := launchPickTimeout
	launchPickTimeout = 50 * time.Millisecond
	t.Cleanup(func() { launchPickTimeout = old })
	f := newFixture(t)
	_, targets := f.withHandoff(true, "b")
	targets.block = make(chan struct{}) // never closed
	start := time.Now()
	if a := f.launch("claude-sonnet-5", t0); !a.Limited || a.AccountID != "" {
		t.Fatalf("launch account after a timed out pick = %+v", a)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("the pick ran %v", took)
	}
}

func TestLaunchAccountRemembersThePickForAMinute(t *testing.T) {
	f := newFixture(t)
	_, targets := f.withHandoff(true, "b")
	for _, at := range []time.Time{t0, t0.Add(59 * time.Second)} {
		if a := f.launch("claude-sonnet-5", at); a.AccountID != "b" {
			t.Fatalf("launch account at %v = %+v", at, a)
		}
	}
	if n := targets.callCount(); n != 1 {
		t.Fatalf("picked %d times within the minute", n)
	}
	// Each model is picked apart: another model's room is another meter.
	f.launch("claude-opus-5", t0)
	f.launch("claude-sonnet-5", t0.Add(time.Minute))
	if n := targets.callCount(); n != 3 || !slices.Equal(targets.models, []string{"claude-sonnet-5", "claude-opus-5", "claude-sonnet-5"}) {
		t.Fatalf("picked %d times for %v", n, targets.models)
	}
	// "None" is remembered too.
	f2 := newFixture(t)
	_, none := f2.withHandoff(true, "")
	f2.launch("claude-sonnet-5", t0)
	f2.launch("claude-sonnet-5", t0.Add(30*time.Second))
	if n := none.callCount(); n != 1 {
		t.Fatalf("picked none %d times within the minute", n)
	}
}

func TestLaunchAccountDropsARememberedAccountAtItsLimit(t *testing.T) {
	f := newFixture(t)
	_, targets := f.withHandoff(true, "")
	targets.next = []string{"b", "c"}
	if a := f.launch("claude-sonnet-5", t0); a.AccountID != "b" {
		t.Fatalf("first launch account = %+v", a)
	}
	// A worker on b hit b's limit within the minute.
	f.store.limits["claude:b"] = domain.LadoAccountLimit{AccountKey: "claude:b", ResetAt: reset, DetectedAt: t0.Add(10 * time.Second)}
	if a := f.launch("claude-sonnet-5", t0.Add(20*time.Second)); a.AccountID != "c" || a.Limited {
		t.Fatalf("launch account after b's limit = %+v", a)
	}
	if n := targets.callCount(); n != 2 || !slices.Contains(targets.excludes[1], "b") {
		t.Fatalf("picked %d times leaving out %v", n, targets.excludes)
	}
}

func TestLaunchAccountPicksOnceForLaunchesAtOnce(t *testing.T) {
	f := newFixture(t)
	_, targets := f.withHandoff(true, "b")
	block := make(chan struct{})
	targets.block, targets.entered = block, make(chan struct{}, 4)
	got := make(chan domain.LadoLaunchAccount, 3)
	for range 3 {
		go func() {
			a, _ := f.svc.LaunchAccount(context.Background(), domain.HarnessClaudeCode, "claude-sonnet-5", t0)
			got <- a
		}()
	}
	<-targets.entered
	// The others wait for the pick, not the lock: a launch of another model
	// picks while it runs.
	targets.mu.Lock()
	targets.block = nil
	targets.mu.Unlock()
	if a := f.launch("claude-opus-5", t0); a.AccountID != "b" {
		t.Fatalf("another model's launch = %+v", a)
	}
	close(block)
	for range 3 {
		if a := <-got; a.AccountID != "b" {
			t.Fatalf("launch account = %+v", a)
		}
	}
	if n := targets.callCount(); n != 2 {
		t.Fatalf("picked %d times", n)
	}
}

func TestLimitNoticeWithTheMoveOn(t *testing.T) {
	f := newFixture(t)
	f.store.ladoProjects = []domain.ProjectID{proj1}
	f.svc.deps.Handoff, f.svc.deps.LaunchTargets = &fakeHandoff{on: true}, &fakeTargets{}
	f.limitAt(t0, sessionLimit)
	f.tick(t0.Add(time.Minute))
	want := "proj-1 LADO 알림: Claude 계정 한도 — 여유 있는 다른 계정이 없으면 새 워커 대기, 20:20 리셋"
	if got := f.store.noticeTexts(); !slices.Equal(got, []string{want}) {
		t.Fatalf("notices = %q", got)
	}
	// With the move off the notice is the one of #92.
	f2 := newFixture(t)
	f2.store.ladoProjects = []domain.ProjectID{proj1}
	f2.svc.deps.Handoff, f2.svc.deps.LaunchTargets = &fakeHandoff{on: false}, &fakeTargets{}
	f2.limitAt(t0, sessionLimit)
	f2.tick(t0.Add(time.Minute))
	if got := f2.store.noticeTexts(); len(got) != 1 || strings.Contains(got[0], "다른 계정") {
		t.Fatalf("notices with the move off = %q", got)
	}
}
