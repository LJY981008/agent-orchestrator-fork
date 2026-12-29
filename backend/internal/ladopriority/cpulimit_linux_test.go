package ladopriority

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// The priority setting off: the cap still gets a scope of its own, outside
// WorkerSlice, with the quota, and nice is left alone.
func TestLadoApplyCapsAnUnslicedScopeWhenOnlyTheLimitIsAsked(t *testing.T) {
	f := &fakeSystemd{cgroup: fakeScopeCgroup(false), cpuMax: "200000 100000"}
	installFake(t, f)
	set := stubPriority(t, 0, nil)
	t.Setenv(domain.LadoLowPriorityEnv, "")
	_ = os.Unsetenv(domain.LadoLowPriorityEnv)
	t.Setenv(domain.LadoCPULimitEnv, "2")
	note := ApplyFromEnv(context.Background())
	if want := "lado cpu limit: cgroup " + fakeScopeCgroup(false) + "; cpu limit 2 (cpu.max 200000 100000)"; note != want {
		t.Fatalf("note = %q, want %q", note, want)
	}
	if _, ok := os.LookupEnv(domain.LadoCPULimitEnv); ok {
		t.Fatal("the cap's mark is still in the environment")
	}
	if len(*set) != 0 {
		t.Fatalf("setpriority calls %v, want none with the priority setting off", *set)
	}
	if len(f.calls) != 1 {
		t.Fatalf("busctl calls %v, want the scope only", f.calls)
	}
	scope := strings.Join(f.calls[0], " ")
	if !strings.Contains(scope, "-42.scope fail 3 ") || !strings.Contains(scope, "CPUQuotaPerSecUSec t 2000000") ||
		strings.Contains(scope, "Slice") {
		t.Fatalf("scope call %q, want three properties with the quota and no slice", scope)
	}
	if !slices.Equal(f.readPaths, []string{fakeScopeCgroup(false) + "/cpu.max"}) {
		t.Fatalf("read %v, want the scope's cpu.max only", f.readPaths)
	}
}

// Both asked: the scope goes in WorkerSlice and carries the quota.
func TestLadoMoveCapsTheWorkerSliceScope(t *testing.T) {
	f := &fakeSystemd{cgroup: fakeScopeCgroup(true), weight: "1", cpuMax: "300000 100000"}
	installFake(t, f)
	note := moveToScope(context.Background(), options{low: true, cpuLimit: 3})
	if want := "cgroup " + fakeScopeCgroup(true) + "; cpu limit 3 (cpu.max 300000 100000)"; note != want {
		t.Fatalf("note = %q, want %q", note, want)
	}
	if len(f.calls) != 2 {
		t.Fatalf("busctl calls %v, want the slice then the scope", f.calls)
	}
	scope := strings.Join(f.calls[1], " ")
	for _, want := range []string{"-42.scope fail 4 ", "Slice s " + WorkerSlice, "CPUQuotaPerSecUSec t 3000000"} {
		if !strings.Contains(scope, want) {
			t.Fatalf("scope call %q lacks %q", scope, want)
		}
	}
}

// The cap off: the scope is the one #248 makes, without a quota.
func TestLadoMoveWithoutTheLimitAddsNoQuota(t *testing.T) {
	f := &fakeSystemd{cgroup: fakeScopeCgroup(true), weight: "1"}
	installFake(t, f)
	moveToScope(context.Background(), options{low: true})
	if len(f.calls) != 2 || slices.Contains(f.calls[1], "CPUQuotaPerSecUSec") {
		t.Fatalf("busctl calls %v, want no quota", f.calls)
	}
	if slices.ContainsFunc(f.readPaths, func(p string) bool { return strings.HasSuffix(p, "/cpu.max") }) {
		t.Fatalf("read %v, want no cpu.max", f.readPaths)
	}
}

func TestLadoMoveSaysWhenCPUMaxDidNotTake(t *testing.T) {
	installFake(t, &fakeSystemd{cgroup: fakeScopeCgroup(false), cpuMax: "max 100000"})
	note := moveToScope(context.Background(), options{cpuLimit: 2})
	if !Failed(note) || !strings.Contains(note, "cpu.max is max 100000, not 200000 100000") {
		t.Fatalf("note = %q, want the cpu.max named", note)
	}
}

// A slice that cannot start costs the lower weight, not the cap.
func TestLadoMoveStillCapsWhenTheSliceCannotStart(t *testing.T) {
	f := &fakeSystemd{
		sliceOut: "Call failed: Access denied", sliceErr: errors.New("exit status 1"),
		cgroup: fakeScopeCgroup(false), cpuMax: "200000 100000",
	}
	installFake(t, f)
	note := moveToScope(context.Background(), options{low: true, cpuLimit: 2})
	if !Failed(note) || !strings.Contains(note, "cpu limit 2 (cpu.max 200000 100000)") {
		t.Fatalf("note = %q, want the slice failure and the cap", note)
	}
	if len(f.calls) != 2 || slices.Contains(f.calls[1], "Slice") {
		t.Fatalf("busctl calls %v, want a scope outside the slice", f.calls)
	}
}

const burnHelperEnv = "AO_LADOPRIORITY_TEST_BURN"

// TestLadoBurnHelper is not a test. TestLadoCPULimitBindsARealScope runs the
// test binary again with the cap's mark: it applies the cap through the real
// user systemd, then burns six cores' worth of goroutines and reports the
// cgroup's cpu.max and the CPU time it got per second of wall time.
func TestLadoBurnHelper(t *testing.T) {
	if os.Getenv(burnHelperEnv) != "1" {
		return
	}
	note := ApplyFromEnv(context.Background())
	cpuMax := ""
	if data, err := os.ReadFile("/proc/self/cgroup"); err == nil {
		if path, ok := unifiedCgroup(string(data)); ok {
			if raw, err := os.ReadFile(cgroupRoot + path + "/cpu.max"); err == nil {
				cpuMax = strings.TrimSpace(string(raw))
			}
		}
	}
	// Go reads cpu.max and would run the burners on two threads by itself;
	// the test is whether the kernel holds six threads to two cores.
	runtime.GOMAXPROCS(8)
	before := cpuTime()
	started := time.Now()
	var stop atomic.Bool
	for range 6 {
		go func() {
			spins := 0
			for !stop.Load() {
				spins++
			}
			_ = spins
		}()
	}
	time.Sleep(2 * time.Second)
	stop.Store(true)
	ratio := (cpuTime() - before).Seconds() / time.Since(started).Seconds()
	os.Stdout.WriteString("note=" + note + "\ncpu.max=" + cpuMax + "\nratio=" + strconv.FormatFloat(ratio, 'f', 2, 64) + "\n")
	os.Exit(0)
}

func cpuTime() time.Duration {
	var usage syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); err != nil {
		return 0
	}
	return time.Duration(usage.Utime.Nano() + usage.Stime.Nano())
}

// The cap through the real user systemd: the scope's cpu.max is two cores,
// and six busy threads get no more than about two cores of CPU time. Skipped
// without a user bus (CI); run it on a desktop with
// `go test ./internal/ladopriority/ -run LadoCPULimitBindsARealScope -v`.
func TestLadoCPULimitBindsARealScope(t *testing.T) {
	if testing.Short() {
		t.Skip("burns CPU for two seconds")
	}
	if runtime.NumCPU() < 3 {
		t.Skip("needs more than two cores to tell a cap from the machine")
	}
	if _, err := exec.LookPath("busctl"); err != nil {
		t.Skip("no busctl")
	}
	probe := exec.Command("busctl", "--user", "status")
	probe.Env = busctlEnv()
	if err := probe.Run(); err != nil {
		t.Skipf("no user bus: %v", err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestLadoBurnHelper$")
	env := []string{burnHelperEnv + "=1", domain.LadoCPULimitEnv + "=2"}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, domain.LadoLowPriorityEnv+"=") && !strings.HasPrefix(kv, domain.LadoCPULimitEnv+"=") &&
			!strings.HasPrefix(kv, burnHelperEnv+"=") && !strings.HasPrefix(kv, helperEnv+"=") {
			env = append(env, kv)
		}
	}
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("helper: %v\n%s", err, out)
	}
	got := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if key, value, ok := strings.Cut(line, "="); ok {
			got[key] = value
		}
	}
	t.Logf("helper: %v", got)
	if Failed(got["note"]) {
		t.Skipf("the user systemd refused the scope: %s", got["note"])
	}
	if got["cpu.max"] != "200000 100000" {
		t.Fatalf("cpu.max = %q, want 200000 100000 (note %q)", got["cpu.max"], got["note"])
	}
	ratio, err := strconv.ParseFloat(got["ratio"], 64)
	if err != nil || ratio > 2.2 {
		t.Fatalf("six burners used %s cores, want at most 2.2", got["ratio"])
	}
}
