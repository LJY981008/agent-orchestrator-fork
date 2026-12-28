package ladopriority

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	aoprocess "github.com/aoagents/agent-orchestrator/backend/internal/process"
)

const (
	// WorkerSlice is the systemd user slice LADO workers run in. It sits beside
	// app.slice and session.slice, not inside background.slice: CFS splits a
	// group's weight over the CPUs it has load on, so app.slice, busy on every
	// core with other programs, kept too little on the cores a worker filled,
	// and background.slice's 30 against it left the screen 61% (#248 step 1).
	// The name has no '-' because systemd reads one as a parent slice.
	WorkerSlice = "ao_lado_workers.slice"
	// workerSliceWeight is the slice's CPUWeight: the least systemd accepts
	// short of idle, so workers still progress while the screen is busy.
	workerSliceWeight = 1
	// moveTimeout bounds the bus calls and the wait for the move together.
	// A chat host must be up within ten seconds.
	moveTimeout   = 2 * time.Second
	movePollEvery = 20 * time.Millisecond
	systemdDest   = "org.freedesktop.systemd1"
	systemdPath   = "/org/freedesktop/systemd1"
	systemdIface  = "org.freedesktop.systemd1.Manager"
	cgroupRoot    = "/sys/fs/cgroup"
	// cpuQuotaPerCore is one core's CPUQuotaPerSecUSec: a second of CPU time
	// every second. cpuMaxPeriod is the period, in microseconds, systemd
	// writes to cpu.max for it.
	cpuQuotaPerCore = 1_000_000
	cpuMaxPeriod    = 100_000
)

// runBusctl, readSelfCgroup and readCgroupFile are replaced in tests.
var (
	runBusctl = func(ctx context.Context, env []string, args ...string) ([]byte, error) {
		cmd := aoprocess.CommandContext(ctx, "busctl", args...)
		cmd.Env = env
		return cmd.CombinedOutput()
	}
	readSelfCgroup = func() (string, error) {
		data, err := os.ReadFile("/proc/self/cgroup")
		return string(data), err
	}
	readCgroupFile = func(cgroup, name string) (string, error) {
		data, err := os.ReadFile(filepath.Join(cgroupRoot, filepath.FromSlash(cgroup), name))
		return string(data), err
	}
	now = time.Now
)

// moveToScope moves this process into a transient scope of its own through
// the user's systemd manager. When opts.low asks for the lower priority the
// scope goes in WorkerSlice, created with its low weight when it is not there
// yet; otherwise systemd puts it where it puts any scope (app.slice), at the
// normal weight. When opts.cpuLimit asks for a cap the scope gets
// CPUQuotaPerSecUSec, so it and everything started in it share that many
// cores' worth of CPU time (issue #257). Both units live only while processes
// are in them and nothing is written under the user's folders. Without a user
// bus, on cgroup v1, or when the call fails, the process stays where it is
// and the note says so; nice still applies.
func moveToScope(ctx context.Context, opts options) string {
	if !opts.low && opts.cpuLimit == 0 {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, moveTimeout)
	defer cancel()
	env := busctlEnv()
	var notes []string
	inSlice := opts.low
	if inSlice {
		sliceArgs := []string{
			"--user", "call", systemdDest, systemdPath, systemdIface, "StartTransientUnit", "ssa(sv)a(sa(sv))",
			WorkerSlice, "fail", "2",
			"CPUWeight", "t", strconv.Itoa(workerSliceWeight),
			"Description", "s", "Agent Orchestrator LADO workers",
			"0",
		}
		// A slice an earlier worker created is reused; its weight is checked below.
		if out, err := runBusctl(ctx, env, sliceArgs...); err != nil && !unitExists(out) {
			note := failure("cgroup "+WorkerSlice, busctlError(out, err))
			// Without a slice the scope would land in one systemd makes with
			// the default weight, which lowers nothing. A cap still needs
			// its scope, so only then is one made, outside the slice.
			if opts.cpuLimit == 0 {
				return note
			}
			notes = append(notes, note)
			inSlice = false
		}
	}
	pid := os.Getpid()
	scope := fmt.Sprintf("ao-lado-worker-%d-%d.scope", pid, now().UnixNano())
	props := [][]string{
		{"PIDs", "au", "1", strconv.Itoa(pid)},
		{"CollectMode", "s", "inactive-or-failed"},
	}
	if inSlice {
		props = append(props, []string{"Slice", "s", WorkerSlice})
	}
	if opts.cpuLimit > 0 {
		props = append(props, []string{"CPUQuotaPerSecUSec", "t", strconv.FormatInt(int64(opts.cpuLimit)*cpuQuotaPerCore, 10)})
	}
	scopeArgs := []string{
		"--user", "call", systemdDest, systemdPath, systemdIface, "StartTransientUnit", "ssa(sv)a(sa(sv))",
		scope, "fail", strconv.Itoa(len(props)),
	}
	for _, prop := range props {
		scopeArgs = append(scopeArgs, prop...)
	}
	scopeArgs = append(scopeArgs, "0")
	if out, err := runBusctl(ctx, env, scopeArgs...); err != nil {
		return strings.Join(append(notes, failure("cgroup "+scope, busctlError(out, err))), "; ")
	}
	// The call returns a job; the move happens when systemd runs it.
	cgroup, err := awaitScope(ctx, scope)
	if err != nil {
		return strings.Join(append(notes, failure("cgroup "+scope, err)), "; ")
	}
	notes = append(notes, "cgroup "+cgroup)
	if inSlice {
		if note := checkSliceWeight(cgroup); note != "" {
			notes = append(notes, note)
		}
	}
	if opts.cpuLimit > 0 {
		notes = append(notes, checkCPUMax(cgroup, opts.cpuLimit))
	}
	return strings.Join(notes, "; ")
}

// checkSliceWeight reads the weight of the slice the scope landed in and
// says so when it is not workerSliceWeight; "" when it is.
func checkSliceWeight(cgroup string) string {
	weight, err := readCgroupFile(filepath.ToSlash(filepath.Dir(cgroup)), "cpu.weight")
	if err != nil {
		return failure("cgroup weight", err)
	}
	if weight = strings.TrimSpace(weight); weight != strconv.Itoa(workerSliceWeight) {
		return fmt.Sprintf("%s cpu.weight is %s, not %d", WorkerSlice, weight, workerSliceWeight)
	}
	return ""
}

// checkCPUMax reads the scope's cpu.max back: systemd turns the quota into
// "<limit*period> <period>" with the 100ms period it always uses.
func checkCPUMax(cgroup string, limit int) string {
	want := fmt.Sprintf("%d %d", int64(limit)*cpuMaxPeriod, cpuMaxPeriod)
	got, err := readCgroupFile(cgroup, "cpu.max")
	if err != nil {
		return failure(fmt.Sprintf("cpu limit %d", limit), err)
	}
	if got = strings.TrimSpace(got); got != want {
		return failure(fmt.Sprintf("cpu limit %d", limit), errors.New("cpu.max is "+got+", not "+want))
	}
	return fmt.Sprintf("cpu limit %d (cpu.max %s)", limit, got)
}

// awaitScope waits until /proc/self/cgroup puts this process in scope and
// returns its cgroup v2 path.
func awaitScope(ctx context.Context, scope string) (string, error) {
	for {
		data, err := readSelfCgroup()
		if err != nil {
			return "", errors.Errorf("read /proc/self/cgroup: %w", err)
		}
		if path, ok := unifiedCgroup(data); ok && strings.HasSuffix(path, "/"+scope) {
			return path, nil
		}
		select {
		case <-ctx.Done():
			return "", errors.New("not moved into " + scope + " in time")
		case <-time.After(movePollEvery):
		}
	}
}

// unifiedCgroup returns the cgroup v2 path from /proc/self/cgroup: the line
// "0::<path>".
func unifiedCgroup(data string) (string, bool) {
	for _, line := range strings.Split(data, "\n") {
		if path, ok := strings.CutPrefix(strings.TrimSpace(line), "0::"); ok {
			return path, true
		}
	}
	return "", false
}

// busctlEnv points busctl at the user's bus. A host started without
// XDG_RUNTIME_DIR gets the usual /run/user/<uid> for this command only.
func busctlEnv() []string {
	env := os.Environ()
	if os.Getenv("XDG_RUNTIME_DIR") == "" {
		env = append(env, "XDG_RUNTIME_DIR=/run/user/"+strconv.Itoa(os.Getuid()))
	}
	return env
}

func unitExists(out []byte) bool {
	text := string(out)
	return strings.Contains(text, "already loaded") || strings.Contains(text, "already exists")
}

func busctlError(out []byte, err error) error {
	if text := strings.TrimSpace(string(out)); text != "" {
		return errors.New(text)
	}
	return err
}
