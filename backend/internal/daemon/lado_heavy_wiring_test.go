package daemon

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ladoheavy"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
)

// LADO fork (#257): every wire of the worker CPU cap and the heavy run turn
// fails quietly when it is missing, so each is checked here: the daemon's own
// environment, the session manager's two sources, the policy file at start
// and on every watch pass, the board the watch and the queue read, and the
// calls in daemon.go.

type ladoHeavySpy struct {
	limit sessionmanager.LadoCPULimitSource
	heavy sessionmanager.LadoHeavySource
}

func (s *ladoHeavySpy) SetLadoCPULimit(src sessionmanager.LadoCPULimitSource) { s.limit = src }
func (s *ladoHeavySpy) SetLadoHeavy(src sessionmanager.LadoHeavySource)       { s.heavy = src }

type ladoHeavyTestSettings struct {
	settings domain.LadoDispatchSettings
	err      error
}

func (s *ladoHeavyTestSettings) LadoDispatchSettings(context.Context) (domain.LadoDispatchSettings, error) {
	return s.settings, s.err
}

type ladoHeavyTestPlans struct {
	plans map[domain.SessionID]ladotask.RunPlan
	err   error
}

func (p ladoHeavyTestPlans) RunPlan(_ context.Context, rec domain.SessionRecord) (ladotask.RunPlan, bool, error) {
	plan, ok := p.plans[rec.ID]
	return plan, ok, p.err
}

func stubLadoHeavyNumCPU(t *testing.T, n int) {
	t.Helper()
	old := ladoHeavyNumCPU
	ladoHeavyNumCPU = func() int { return n }
	t.Cleanup(func() { ladoHeavyNumCPU = old })
}

func TestLadoHeavyWiringGivesTheSessionManagerBothSources(t *testing.T) {
	ctx := context.Background()
	stubLadoHeavyNumCPU(t, 20)
	for _, name := range ladoHeavyMarks {
		t.Setenv(name, "inherited")
	}
	settings := &ladoHeavyTestSettings{settings: domain.DefaultLadoDispatchSettings()}
	plans := ladoHeavyTestPlans{plans: map[domain.SessionID]ladotask.RunPlan{
		"w": {Plan: domain.LadoPlan{TestCommands: []string{"go test ./...", "npm run lint"}}},
	}}
	spy := &ladoHeavySpy{}
	wireLadoHeavyTo(spy, settings, plans, ladoRoutineTestLog())
	for _, name := range []string{domain.LadoHeavyEnv, domain.LadoHeavyTurnEnv, domain.LadoCPULimitEnv} {
		if _, ok := os.LookupEnv(name); ok {
			t.Fatalf("the daemon kept %s in its own environment", name)
		}
	}
	if spy.limit == nil || spy.heavy == nil {
		t.Fatalf("sources: cap %v, plan commands %v; want both", spy.limit != nil, spy.heavy != nil)
	}
	wantLimit := func(want int) {
		t.Helper()
		if got, err := spy.limit(ctx); err != nil || got != want {
			t.Fatalf("cap = %d, %v; want %d", got, err, want)
		}
	}
	wantLimit(4) // automatic on 20 cores
	settings.settings.WorkerCPULimit = 0
	wantLimit(0)
	settings.settings.WorkerCPULimit = 6
	wantLimit(6)
	settings.err = errors.New("disk gone")
	if _, err := spy.limit(ctx); err == nil {
		t.Fatal("an unreadable setting gave no error")
	}

	if got, err := spy.heavy(ctx, domain.SessionRecord{ID: "w"}); err != nil || !slices.Equal(got, []string{"go test ./...", "npm run lint"}) {
		t.Fatalf("plan commands = %q, %v; want the plan's", got, err)
	}
	if got, err := spy.heavy(ctx, domain.SessionRecord{ID: "no-plan"}); err != nil || got != nil {
		t.Fatalf("plan commands without a plan = %q, %v; want none", got, err)
	}
	broken := &ladoHeavySpy{}
	wireLadoHeavyTo(broken, settings, ladoHeavyTestPlans{err: errors.New("blob gone")}, ladoRoutineTestLog())
	if _, err := broken.heavy(ctx, domain.SessionRecord{ID: "w"}); err == nil {
		t.Fatal("an unreadable plan gave no error")
	}

	// The daemon's real session manager keeps both sources.
	manager := sessionmanager.New(sessionmanager.Deps{DataDir: t.TempDir()})
	wireLadoHeavyTo(manager, settings, plans, ladoRoutineTestLog())
	for _, field := range []string{"ladoCPULimit", "ladoHeavy"} {
		if reflect.ValueOf(manager).Elem().FieldByName(field).IsNil() {
			t.Fatalf("*sessionmanager.Manager did not keep %s", field)
		}
	}

	var logged bytes.Buffer
	wireLadoHeavyTo(struct{}{}, settings, plans, slog.New(slog.NewTextHandler(&logged, nil)))
	if !strings.Contains(logged.String(), "level=ERROR") {
		t.Fatalf("a session manager without the setters logged %q, want an error", logged.String())
	}
}

func readLadoHeavyPolicy(t *testing.T, dataDir string) int {
	t.Helper()
	policy, err := ladoheavy.ReadPolicy(dataDir)
	if err != nil {
		t.Fatalf("read policy: %v", err)
	}
	return policy.MaxRuns
}

// The policy file follows the setting, comes back when removed and keeps its
// last value while the setting cannot be read; old wait records go.
func TestLadoHeavyPolicyFollowsTheSetting(t *testing.T) {
	ctx := context.Background()
	stubLadoHeavyNumCPU(t, 20)
	dataDir := t.TempDir()
	settings := &ladoHeavyTestSettings{settings: domain.DefaultLadoDispatchSettings()}
	now := time.Now()
	policy := &ladoHeavyPolicy{dataDir: dataDir, store: settings, now: func() time.Time { return now }, log: ladoRoutineTestLog()}

	policy.sync(ctx)
	if got := readLadoHeavyPolicy(t, dataDir); got != 2 {
		t.Fatalf("automatic turn count on 20 cores = %d, want 2", got)
	}
	settings.settings.MaxHeavyRuns = 0
	policy.sync(ctx)
	if got := readLadoHeavyPolicy(t, dataDir); got != 0 {
		t.Fatalf("turn count turned off = %d, want 0", got)
	}
	settings.settings.MaxHeavyRuns = 3
	if err := os.RemoveAll(ladoheavy.Dir(dataDir)); err != nil {
		t.Fatal(err)
	}
	policy.sync(ctx)
	if got := readLadoHeavyPolicy(t, dataDir); got != 3 {
		t.Fatalf("turn count after the folder went = %d, want 3", got)
	}
	settings.err = errors.New("disk gone")
	policy.sync(ctx)
	if got := readLadoHeavyPolicy(t, dataDir); got != 3 {
		t.Fatalf("turn count with an unreadable setting = %d, want the last 3", got)
	}

	waited := filepath.Join(ladoheavy.Dir(dataDir), "waited")
	if err := os.MkdirAll(waited, 0o750); err != nil {
		t.Fatal(err)
	}
	for name, age := range map[string]time.Duration{"old": ladoHeavyWaitKeep + time.Hour, "recent": time.Hour} {
		path := filepath.Join(waited, name)
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	policy.sync(ctx)
	if _, err := os.Stat(filepath.Join(waited, "old")); !os.IsNotExist(err) {
		t.Fatalf("an old wait record stayed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(waited, "recent")); err != nil {
		t.Fatalf("a recent wait record went: %v", err)
	}
}

// The watch loop writes the policy when it starts and on every pass; the
// watch reads the turn board and so does the queue.
func TestLadoHeavyWatchKeepsThePolicyAndReadsTheBoard(t *testing.T) {
	stubLadoHeavyNumCPU(t, 20)
	store := ladoRoutineTestStore(t)
	dataDir := t.TempDir()
	cfg := config.Config{DataDir: dataDir, StateDir: t.TempDir()}
	w := wireLadoWatch(cfg, store, ladoWatchHooks{}, nil, nil, nil, ladoRoutineTestLog())
	if w.heavy == nil {
		t.Fatal("the watch services have no heavy run policy")
	}
	board := reflect.ValueOf(w.watch).Elem().FieldByName("deps").FieldByName("HeavyRuns")
	if board.IsNil() {
		t.Fatal("the worker watch reads no turn board: waiting workers would show as stalled")
	}
	if got := board.Elem(); got.Type() != reflect.TypeOf(ladoheavy.Board{}) || got.FieldByName("DataDir").String() != dataDir {
		t.Fatalf("the worker watch reads a %s of %q, want the board of %s", got.Type(), got.FieldByName("DataDir"), dataDir)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := startLadoWatch(ctx, ladoWatchServices{heavy: w.heavy}, time.Hour, ladoRoutineTestLog())
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := ladoheavy.ReadPolicy(dataDir); err == nil {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("the watch loop wrote no policy at start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	<-done
	if got := readLadoHeavyPolicy(t, dataDir); got != 2 {
		t.Fatalf("policy at start = %d, want the automatic 2", got)
	}

	if err := os.RemoveAll(ladoheavy.Dir(dataDir)); err != nil {
		t.Fatal(err)
	}
	runLadoWatchPass(context.Background(), ladoWatchServices{heavy: w.heavy}, ladoRoutineTestLog())
	if got := readLadoHeavyPolicy(t, dataDir); got != 2 {
		t.Fatalf("policy after a pass = %d, want 2", got)
	}
}

// daemon.go wires the cap and the turn right after the worker priority, and
// the queue reads the board; without these lines nothing else fails.
func TestLadoDaemonWiresTheHeavyRuns(t *testing.T) {
	for file, lines := range map[string][]string{
		"daemon.go":      {"wireLadoHeavy(cfg, wiredSessMgr, store, log)"},
		"lado_wiring.go": {"HeavyRuns: ladoHeavyBoard(cfg)"},
		"lado_watch_wiring.go": {
			"HeavyRuns: ladoHeavyBoard(cfg)", "newLadoHeavyPolicy(cfg, store, log)", "w.heavy.sync(ctx)",
			"gradle: newLadoGradleSweep(cfg, hooks.sessions, store, log)", "w.gradle.sweep(ctx)",
		},
	} {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range lines {
			if !strings.Contains(string(src), line) {
				t.Errorf("%s lost %q: LADO's workers would run uncapped or out of turn, or show as stalled while they wait", file, line)
			}
		}
	}
}
