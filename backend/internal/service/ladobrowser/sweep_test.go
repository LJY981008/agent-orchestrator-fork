package ladobrowser

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

type fakeSessions []domain.SessionRecord

func (f fakeSessions) ListAllSessions(context.Context) ([]domain.SessionRecord, error) {
	return f, nil
}

type runCall struct {
	dir  string
	env  []string
	args []string
}

type fakeRunner struct {
	mu    sync.Mutex
	calls []runCall
	err   error
}

func (f *fakeRunner) run(_ context.Context, dir string, env []string, args ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, runCall{dir: dir, env: env, args: args})
	return f.err
}

func (f *fakeRunner) dirs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		out = append(out, c.dir)
	}
	sort.Strings(out)
	return out
}

type fakeAlive struct {
	alive map[string]bool
	err   map[string]error
	asked []string
}

func (f *fakeAlive) check(_ context.Context, dir string) (bool, error) {
	f.asked = append(f.asked, dir)
	return f.alive[dir], f.err[dir]
}

// sweepFixture prepares a session folder for each id and dates its last use.
type sweepFixture struct {
	data    string
	environ []string
	now     time.Time
	plans   map[string]Plan
}

func newSweepFixture(t *testing.T) *sweepFixture {
	t.Helper()
	return &sweepFixture{
		data:    shortTempDir(t),
		environ: []string{"PATH=/usr/bin", "PLAYWRIGHT_CLI_SESSION=leak"},
		now:     time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC),
		plans:   map[string]Plan{},
	}
}

func (f *sweepFixture) prepare(t *testing.T, id string, age time.Duration) Plan {
	t.Helper()
	plan, err := LaunchPlan(f.data, id, f.environ)
	if err != nil {
		t.Fatal(err)
	}
	if err := Prepare(plan); err != nil {
		t.Fatal(err)
	}
	when := f.now.Add(-age)
	for _, p := range []string{filepath.Join(plan.Dir, "session"), plan.Dir} {
		if err := os.Chtimes(p, when, when); err != nil {
			t.Fatal(err)
		}
	}
	f.plans[id] = plan
	return plan
}

func (f *sweepFixture) installCLI(t *testing.T) {
	t.Helper()
	script := CLIScript(f.data)
	if err := os.MkdirAll(filepath.Dir(script), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte("// fake"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func exists(t *testing.T, p string) bool {
	t.Helper()
	_, err := os.Lstat(p)
	return err == nil
}

func TestSweepClosesAndRemovesEndedSessionFolders(t *testing.T) {
	f := newSweepFixture(t)
	f.installCLI(t)
	ended := f.prepare(t, "ended", time.Hour)
	missing := f.prepare(t, "missing", time.Hour)
	stillUsed := f.prepare(t, "still-used", time.Hour)
	unknown := f.prepare(t, "unknown", time.Hour)
	live := f.prepare(t, "live", time.Hour)
	fresh := f.prepare(t, "fresh", time.Minute)
	// A daemon killed before it could clean up leaves its .session file.
	leftover := filepath.Join(ended.Dir, "d", "0123456789abcdef", "default.session")
	if err := os.MkdirAll(filepath.Dir(leftover), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(leftover, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Things the sweeper must leave alone.
	outside := filepath.Join(f.data, "lado", "keep.txt")
	if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(f.data, "lado", "browser")
	notAKey := filepath.Join(root, "not-a-session-key")
	if err := os.MkdirAll(notAKey, 0o700); err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	link := filepath.Join(root, "abcdefabcdef")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	old := f.now.Add(-time.Hour)
	_ = os.Chtimes(notAKey, old, old)

	runner := &fakeRunner{}
	alive := &fakeAlive{
		alive: map[string]bool{stillUsed.Dir: true},
		err:   map[string]error{unknown.Dir: ErrAliveUnknown},
	}
	s := &Sweeper{
		DataDir: f.data,
		Sessions: fakeSessions{
			{ID: "ended", IsTerminated: true},
			{ID: "still-used", IsTerminated: true},
			{ID: "unknown", IsTerminated: true},
			{ID: "live"},
			{ID: "fresh", IsTerminated: true},
		},
		Run:     runner.run,
		Alive:   alive.check,
		Environ: f.environ,
		Clock:   func() time.Time { return f.now },
	}
	res, err := s.Sweep(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	wantRun := []string{ended.Dir, missing.Dir, stillUsed.Dir, unknown.Dir}
	sort.Strings(wantRun)
	if got := runner.dirs(); !reflect.DeepEqual(got, wantRun) {
		t.Fatalf("close-all ran in %v, want %v", got, wantRun)
	}
	for _, c := range runner.calls {
		var id string
		for k, p := range f.plans {
			if p.Dir == c.dir {
				id = k
			}
		}
		want, err := LaunchPlan(f.data, id, f.environ)
		if err != nil {
			t.Fatal(err)
		}
		if c.dir != want.Cwd || !reflect.DeepEqual(c.env, want.Env) {
			t.Errorf("%s: close-all ran in %q with %v, want LaunchPlan's %q and %v", id, c.dir, c.env, want.Cwd, want.Env)
		}
		if wantArgs := append(append([]string(nil), want.NodeArgs...), "close-all"); !reflect.DeepEqual(c.args, wantArgs) {
			t.Errorf("%s: args %v, want %v", id, c.args, wantArgs)
		}
	}
	for _, gone := range []Plan{ended, missing} {
		if exists(t, gone.Dir) {
			t.Errorf("%s stays, want removed", gone.Dir)
		}
	}
	for _, kept := range []Plan{stillUsed, unknown, live, fresh} {
		if !exists(t, kept.Dir) {
			t.Errorf("%s was removed, want kept", kept.Dir)
		}
	}
	for _, p := range []string{outside, notAKey, link, target} {
		if !exists(t, p) {
			t.Errorf("%s was removed", p)
		}
	}
	for _, d := range alive.asked {
		if d == live.Dir || d == fresh.Dir {
			t.Errorf("Alive was asked about %s", d)
		}
	}
	if len(res.Removed) != 2 || len(res.Kept) != 4 {
		t.Errorf("result %+v, want 2 removed and 4 kept", res)
	}
}

func TestSweepKeepsAFolderInUseEvenWhenCloseAllSucceeds(t *testing.T) {
	f := newSweepFixture(t)
	f.installCLI(t)
	plan := f.prepare(t, "ended", time.Hour)
	runner := &fakeRunner{} // close-all exits 0
	s := &Sweeper{
		DataDir:  f.data,
		Sessions: fakeSessions{{ID: "ended", IsTerminated: true}},
		Run:      runner.run,
		Alive:    func(context.Context, string) (bool, error) { return true, nil },
		Clock:    func() time.Time { return f.now },
	}
	if _, err := s.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 1 || !exists(t, plan.Dir) {
		t.Fatalf("calls %d, folder kept %v", len(runner.calls), exists(t, plan.Dir))
	}
}

func TestSweepChecksAliveWithoutTheCLI(t *testing.T) {
	f := newSweepFixture(t)
	plan := f.prepare(t, "ended", time.Hour)
	runner := &fakeRunner{}
	alive := &fakeAlive{}
	s := &Sweeper{
		DataDir:  f.data,
		Sessions: fakeSessions{},
		Run:      runner.run,
		Alive:    alive.check,
		Clock:    func() time.Time { return f.now },
	}
	if _, err := s.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("close-all ran without the CLI installed")
	}
	if len(alive.asked) != 1 || exists(t, plan.Dir) {
		t.Fatalf("asked %v, folder kept %v", alive.asked, exists(t, plan.Dir))
	}
}

func TestSweepSkipsCloseAllWithoutTheWorkspaceFolder(t *testing.T) {
	f := newSweepFixture(t)
	f.installCLI(t)
	noMarker := f.prepare(t, "no-marker", time.Hour)
	withConfig := f.prepare(t, "with-config", time.Hour)
	if err := os.Remove(filepath.Join(noMarker.Dir, ".playwright")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(withConfig.Dir, ".playwright", "cli.config.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{}
	s := &Sweeper{
		DataDir:  f.data,
		Sessions: fakeSessions{},
		Run:      runner.run,
		Alive:    func(context.Context, string) (bool, error) { return false, nil },
		Clock:    func() time.Time { return f.now },
	}
	if _, err := s.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("close-all ran in %v", runner.dirs())
	}
}

func TestSweepRecordsCloseAllFailureAndGoesOn(t *testing.T) {
	f := newSweepFixture(t)
	f.installCLI(t)
	plan := f.prepare(t, "ended", time.Hour)
	runner := &fakeRunner{err: errors.New("node: not found")}
	s := &Sweeper{
		DataDir:  f.data,
		Sessions: fakeSessions{},
		Run:      runner.run,
		Alive:    func(context.Context, string) (bool, error) { return false, nil },
		Clock:    func() time.Time { return f.now },
	}
	if _, err := s.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if exists(t, plan.Dir) {
		t.Fatal("folder kept after a failed close-all with no process left")
	}
}

func TestSweepWithoutAFolderDoesNothing(t *testing.T) {
	s := &Sweeper{DataDir: t.TempDir()}
	if res, err := s.Sweep(context.Background()); err != nil || len(res.Removed)+len(res.Kept) != 0 {
		t.Fatalf("Sweep = %+v, %v", res, err)
	}
	if res, err := (&Sweeper{}).Sweep(context.Background()); err != nil || len(res.Removed) != 0 {
		t.Fatalf("Sweep with no data folder = %+v, %v", res, err)
	}
}

// lockedBuffer is a log sink the sweeper and the test share.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) take() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.buf.String()
	b.buf.Reset()
	return out
}

func TestSweepRunsCloseAllOnceForAFolderAliveCannotJudge(t *testing.T) {
	f := newSweepFixture(t)
	f.installCLI(t)
	plan := f.prepare(t, "ended", time.Hour)
	runner := &fakeRunner{}
	judge := ErrAliveUnknown
	logs := &lockedBuffer{}
	s := &Sweeper{
		DataDir:  f.data,
		Sessions: fakeSessions{{ID: "ended", IsTerminated: true}},
		Run:      runner.run,
		Alive: func(context.Context, string) (bool, error) {
			return false, judge
		},
		Clock: func() time.Time { return f.now },
		Log:   slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}
	sweep := func() SweepResult {
		t.Helper()
		res, err := s.Sweep(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	warns := func(out string) int { return strings.Count(out, "level=WARN") }

	if res := sweep(); len(res.Kept) != 1 || len(runner.calls) != 1 {
		t.Fatalf("first sweep: kept %v, close-all calls %d", res.Kept, len(runner.calls))
	}
	if n := warns(logs.take()); n != 1 {
		t.Fatalf("first sweep logged %d warnings, want 1", n)
	}
	for i := 0; i < 2; i++ {
		if res := sweep(); len(res.Kept) != 1 || len(runner.calls) != 1 {
			t.Fatalf("later sweep %d: kept %v, close-all calls %d, want still 1", i, res.Kept, len(runner.calls))
		}
		out := logs.take()
		if n := warns(out); n != 0 || !strings.Contains(out, "level=DEBUG") {
			t.Fatalf("later sweep %d logged %d warnings (want 0, one debug line): %s", i, n, out)
		}
	}

	// A restored session uses the folder again: the next sweep after its
	// grace treats it as a new use and runs close-all once more.
	f.now = f.now.Add(2 * time.Hour)
	used := f.now.Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(plan.Dir, "session"), used, used); err != nil {
		t.Fatal(err)
	}
	if sweep(); len(runner.calls) != 2 {
		t.Fatalf("close-all calls %d after a new use, want 2", len(runner.calls))
	}
	if n := warns(logs.take()); n != 1 {
		t.Fatalf("new use logged %d warnings, want 1", n)
	}

	// Once Alive can judge, the folder goes and is forgotten.
	judge = nil
	if res := sweep(); len(res.Removed) != 1 || exists(t, plan.Dir) {
		t.Fatalf("judged sweep: removed %v, folder kept %v", res.Removed, exists(t, plan.Dir))
	}
	if len(s.unknown) != 0 {
		t.Fatalf("sweeper still remembers %v", s.unknown)
	}
}
