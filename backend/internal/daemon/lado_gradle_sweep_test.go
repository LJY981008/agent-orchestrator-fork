package daemon

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ladoheavy"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
)

// ladoGradleTestGuard answers WithEndedLadoRunSession from guards, running fn
// for LadoReapRan, and records the sessions asked about.
type ladoGradleTestGuard struct {
	guards map[domain.SessionID]sessionmanager.LadoReapGuard
	errs   map[domain.SessionID]error
	asked  []domain.SessionID
}

func (g *ladoGradleTestGuard) WithEndedLadoRunSession(ctx context.Context, id domain.SessionID, fn func(context.Context) error) (sessionmanager.LadoReapGuard, error) {
	g.asked = append(g.asked, id)
	res := g.guards[id]
	if res == sessionmanager.LadoReapRan {
		return res, fn(ctx)
	}
	return res, g.errs[id]
}

type ladoGradleTestRecords struct {
	records map[domain.SessionID]bool
	errs    map[domain.SessionID]error
}

func (r ladoGradleTestRecords) GetSession(_ context.Context, id domain.SessionID) (domain.SessionRecord, bool, error) {
	return domain.SessionRecord{ID: id}, r.records[id], r.errs[id]
}

// ladoGradleTestRegistry makes session's registry folder, with a version
// folder and a file in it as Gradle leaves them, and returns its path.
func ladoGradleTestRegistry(t *testing.T, dataDir, session string) string {
	t.Helper()
	dir := ladoheavy.GradleSessionDir(dataDir, session)
	if err := os.MkdirAll(filepath.Join(dir, "8.14"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "8.14", "registry.bin"), []byte("r"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func ladoGradleTestExists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Lstat(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return err == nil
}

// An ended worker's folder and the folder of a session with no record go;
// a live, busy or unreadable session's folder stays, and so do names that
// are no session's, plain files and symbolic links, which are never asked
// about.
func TestLadoGradleSweepDeletesEndedWorkersOnly(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	guard := &ladoGradleTestGuard{
		guards: map[domain.SessionID]sessionmanager.LadoReapGuard{
			"ended": sessionmanager.LadoReapRan, "busy": sessionmanager.LadoReapBusy,
			"gone": sessionmanager.LadoReapNotTarget, "live": sessionmanager.LadoReapNotTarget,
			"unreadable": sessionmanager.LadoReapNotTarget, "guard error": sessionmanager.LadoReapNotTarget,
			"bad row": sessionmanager.LadoReapBusy,
		},
		errs: map[domain.SessionID]error{"guard error": errors.New("store gone"), "bad row": errors.New("store gone")},
	}
	records := ladoGradleTestRecords{
		records: map[domain.SessionID]bool{"live": true},
		errs:    map[domain.SessionID]error{"unreadable": errors.New("store gone")},
	}
	want := map[string]bool{}
	for session := range guard.guards {
		dir := ladoGradleTestRegistry(t, dataDir, string(session))
		want[dir] = session != "ended" && session != "gone"
	}
	root := ladoheavy.GradleDir(dataDir)
	for _, name := range []string{"x-zz", "x-61"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0o750); err != nil {
			t.Fatal(err)
		}
		want[filepath.Join(root, name)] = true
	}
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	want[file] = true
	outside := ladoGradleTestRegistry(t, t.TempDir(), "outside")
	if runtime.GOOS != "windows" {
		link := filepath.Join(root, "linked")
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
		want[link] = true
	}

	var logged bytes.Buffer
	sweep := newLadoGradleSweep(config.Config{DataDir: dataDir}, guard, records, slog.New(slog.NewTextHandler(&logged, nil)))
	sweep.sweep(ctx)
	for path, kept := range want {
		if got := ladoGradleTestExists(t, path); got != kept {
			t.Errorf("%s: exists = %v, want %v", path, got, kept)
		}
	}
	if !ladoGradleTestExists(t, filepath.Join(outside, "8.14", "registry.bin")) {
		t.Error("the sweep deleted what a symbolic link points at")
	}
	slices.Sort(guard.asked)
	if wantAsked := []domain.SessionID{"bad row", "busy", "ended", "gone", "guard error", "live", "unreadable"}; !slices.Equal(guard.asked, wantAsked) {
		t.Errorf("asked = %q, want %q", guard.asked, wantAsked)
	}
	if logged.Len() != 0 {
		t.Errorf("the sweep logged %q, want nothing", logged.String())
	}

	sweep.sweep(ctx)
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	sweep.sweep(ctx)
	if logged.Len() != 0 {
		t.Errorf("a sweep without the folder logged %q, want nothing", logged.String())
	}
}

// Without the session manager, as in tests of other parts, the sweep deletes
// nothing; a session manager without the guard also gets a warning.
func TestLadoGradleSweepNeedsTheGuard(t *testing.T) {
	dataDir := t.TempDir()
	dir := ladoGradleTestRegistry(t, dataDir, "ended")
	for _, tc := range []struct {
		name     string
		sessions any
		warned   bool
	}{
		{"none", nil, false},
		{"no guard", struct{}{}, true},
	} {
		var logged bytes.Buffer
		sweep := newLadoGradleSweep(config.Config{DataDir: dataDir}, tc.sessions, ladoGradleTestRecords{}, slog.New(slog.NewTextHandler(&logged, nil)))
		sweep.sweep(context.Background())
		if !ladoGradleTestExists(t, dir) {
			t.Fatalf("%s: the folder went", tc.name)
		}
		if got := strings.Contains(logged.String(), "level=WARN"); got != tc.warned {
			t.Fatalf("%s: logged %q, want a warning %v", tc.name, logged.String(), tc.warned)
		}
	}
	var nilSweep *ladoGradleSweep
	nilSweep.sweep(context.Background())
}

// The watch sweeps when it starts and on every pass, with the daemon's
// store reading the records.
func TestLadoGradleSweepRunsWithTheWatch(t *testing.T) {
	stubLadoHeavyNumCPU(t, 20)
	store := ladoRoutineTestStore(t)
	dataDir := t.TempDir()
	guard := &ladoGradleTestGuard{guards: map[domain.SessionID]sessionmanager.LadoReapGuard{"gone": sessionmanager.LadoReapNotTarget}}
	w := wireLadoWatch(config.Config{DataDir: dataDir, StateDir: t.TempDir()}, store, ladoWatchHooks{sessions: guard}, nil, nil, nil, ladoRoutineTestLog())
	if w.gradle == nil || w.gradle.sessions == nil {
		t.Fatal("the watch services have no Gradle sweep over the session manager")
	}
	dir := ladoGradleTestRegistry(t, dataDir, "gone")

	ctx, cancel := context.WithCancel(context.Background())
	done := startLadoWatch(ctx, ladoWatchServices{gradle: w.gradle}, time.Hour, ladoRoutineTestLog())
	deadline := time.Now().Add(10 * time.Second)
	for ladoGradleTestExists(t, dir) {
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("the watch loop swept nothing at start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	<-done

	dir = ladoGradleTestRegistry(t, dataDir, "gone")
	runLadoWatchPass(context.Background(), ladoWatchServices{gradle: w.gradle}, ladoRoutineTestLog())
	if ladoGradleTestExists(t, dir) {
		t.Fatal("a watch pass swept nothing")
	}
}
