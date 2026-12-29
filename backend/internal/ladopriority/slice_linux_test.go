package ladopriority

import (
	"context"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const fakeUserService = "/user.slice/user-1000.slice/user@1000.service"

// fakeScopeCgroup is the cgroup the fakes move this process to: the scope
// moveToScope names at the fake time 42, in WorkerSlice or in app.slice.
func fakeScopeCgroup(inSlice bool) string {
	slice := "app.slice"
	if inSlice {
		slice = WorkerSlice
	}
	return fakeUserService + "/" + slice + "/ao-lado-worker-" + itoa(os.Getpid()) + "-42.scope"
}

// stubSystemdForTest makes the move succeed without the user's systemd, so
// the inheritance helper does not leave units on the machine running tests.
func stubSystemdForTest() {
	now = func() time.Time { return time.Unix(0, 42) }
	inSlice := true
	runBusctl = func(_ context.Context, _ []string, args ...string) ([]byte, error) {
		if slices.Contains(args, "PIDs") {
			inSlice = slices.Contains(args, "Slice")
		}
		return nil, nil
	}
	readSelfCgroup = func() (string, error) { return "0::" + fakeScopeCgroup(inSlice) + "\n", nil }
	readCgroupFile = func(_, name string) (string, error) {
		if name == "cpu.max" {
			return "200000 100000\n", nil
		}
		return "1\n", nil
	}
}

type fakeSystemd struct {
	calls     [][]string
	envs      [][]string
	sliceOut  string
	sliceErr  error
	scopeErr  error
	cgroup    string
	weight    string
	cpuMax    string
	readPaths []string
}

func installFake(t *testing.T, f *fakeSystemd) {
	t.Helper()
	oldRun, oldRead, oldFile, oldNow := runBusctl, readSelfCgroup, readCgroupFile, now
	t.Cleanup(func() { runBusctl, readSelfCgroup, readCgroupFile, now = oldRun, oldRead, oldFile, oldNow })
	now = func() time.Time { return time.Unix(0, 42) }
	runBusctl = func(_ context.Context, env []string, args ...string) ([]byte, error) {
		f.calls = append(f.calls, args)
		f.envs = append(f.envs, env)
		if slices.Contains(args, WorkerSlice) && !slices.Contains(args, "Slice") {
			return []byte(f.sliceOut), f.sliceErr
		}
		if f.scopeErr != nil {
			return []byte("Call failed: Access denied"), f.scopeErr
		}
		return []byte(`o "/org/freedesktop/systemd1/job/1"`), nil
	}
	readSelfCgroup = func() (string, error) { return "0::" + f.cgroup + "\n", nil }
	readCgroupFile = func(cgroup, name string) (string, error) {
		f.readPaths = append(f.readPaths, cgroup+"/"+name)
		if name == "cpu.max" {
			return f.cpuMax + "\n", nil
		}
		return f.weight + "\n", nil
	}
}

func TestMoveCreatesTheSliceThenMovesThisProcess(t *testing.T) {
	f := &fakeSystemd{cgroup: fakeScopeCgroup(true), weight: "1"}
	installFake(t, f)
	note := moveToScope(context.Background(), options{low: true})
	if note != "cgroup "+fakeScopeCgroup(true) {
		t.Fatalf("note = %q", note)
	}
	if len(f.calls) != 2 {
		t.Fatalf("busctl calls %v, want the slice then the scope", f.calls)
	}
	slice := strings.Join(f.calls[0], " ")
	if !strings.Contains(slice, "--user call org.freedesktop.systemd1 /org/freedesktop/systemd1 org.freedesktop.systemd1.Manager StartTransientUnit") ||
		!strings.Contains(slice, WorkerSlice+" fail 2 CPUWeight t 1 ") {
		t.Fatalf("slice call %q", slice)
	}
	scope := strings.Join(f.calls[1], " ")
	pid := os.Getpid()
	for _, want := range []string{
		"ao-lado-worker-" + itoa(pid) + "-42.scope fail 3",
		"PIDs au 1 " + itoa(pid),
		"Slice s " + WorkerSlice,
		"CollectMode s inactive-or-failed",
	} {
		if !strings.Contains(scope, want) {
			t.Fatalf("scope call %q lacks %q", scope, want)
		}
	}
	if want := fakeUserService + "/" + WorkerSlice + "/cpu.weight"; !slices.Equal(f.readPaths, []string{want}) {
		t.Fatalf("read %v, want the slice's weight %s", f.readPaths, want)
	}
}

func TestMoveReusesAnExistingSlice(t *testing.T) {
	f := &fakeSystemd{
		sliceOut: "Call failed: Unit " + WorkerSlice + " was already loaded or has a fragment file.",
		sliceErr: errors.New("exit status 1"), cgroup: fakeScopeCgroup(true), weight: "1",
	}
	installFake(t, f)
	if note := moveToScope(context.Background(), options{low: true}); Failed(note) || len(f.calls) != 2 {
		t.Fatalf("note %q after calls %v, want the scope started in the existing slice", note, f.calls)
	}
}

func TestMoveSaysWhenTheSliceWeightIsNotOne(t *testing.T) {
	installFake(t, &fakeSystemd{cgroup: fakeScopeCgroup(true), weight: "100"})
	if note := moveToScope(context.Background(), options{low: true}); !strings.Contains(note, "cpu.weight is 100") {
		t.Fatalf("note = %q, want the slice weight named", note)
	}
}

// Without a slice the scope would land in one systemd makes with the default
// weight, which lowers nothing; the move is skipped.
func TestMoveStopsWhenTheSliceCannotStart(t *testing.T) {
	f := &fakeSystemd{sliceOut: "Failed to connect to bus: No such file or directory", sliceErr: errors.New("exit status 1")}
	installFake(t, f)
	note := moveToScope(context.Background(), options{low: true})
	if !Failed(note) || !strings.Contains(note, "Failed to connect to bus") || len(f.calls) != 1 {
		t.Fatalf("note %q after calls %v, want a failure and no scope call", note, f.calls)
	}
}

func TestMoveReportsAScopeFailure(t *testing.T) {
	installFake(t, &fakeSystemd{scopeErr: errors.New("exit status 1")})
	if note := moveToScope(context.Background(), options{low: true}); !Failed(note) || !strings.Contains(note, "Access denied") {
		t.Fatalf("note = %q, want the scope failure", note)
	}
}

func TestMoveGivesUpWhenTheProcessDoesNotMove(t *testing.T) {
	installFake(t, &fakeSystemd{cgroup: "/user.slice/user-1000.slice/user@1000.service/app.slice/app-orchestrator-1.scope"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	started := time.Now()
	if note := moveToScope(ctx, options{low: true}); !Failed(note) || !strings.Contains(note, "not moved") {
		t.Fatalf("note = %q, want a timeout failure", note)
	}
	if time.Since(started) > time.Second {
		t.Fatal("the wait ignored the context")
	}
}

func TestBusctlGetsARuntimeDirWhenTheHostHasNone(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "")
	f := &fakeSystemd{cgroup: fakeScopeCgroup(true), weight: "1"}
	installFake(t, f)
	moveToScope(context.Background(), options{low: true})
	if want := "XDG_RUNTIME_DIR=/run/user/" + itoa(os.Getuid()); len(f.envs) == 0 || !slices.Contains(f.envs[0], want) {
		t.Fatalf("busctl env lacks %s", want)
	}
	if os.Getenv("XDG_RUNTIME_DIR") != "" {
		t.Fatal("the host's own environment changed")
	}
}

func TestUnifiedCgroupReadsTheV2Line(t *testing.T) {
	if path, ok := unifiedCgroup("12:cpu,cpuacct:/a\n0::/b/c.scope\n"); !ok || path != "/b/c.scope" {
		t.Fatalf("unifiedCgroup = %q, %v", path, ok)
	}
	if _, ok := unifiedCgroup("12:cpu,cpuacct:/a\n"); ok {
		t.Fatal("a cgroup v1 file has no unified path")
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
