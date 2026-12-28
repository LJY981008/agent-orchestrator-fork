package ladopriority

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

const helperEnv = "AO_LADOPRIORITY_TEST_HELPER"

func TestApplyFromEnvWithoutTheMarkDoesNothing(t *testing.T) {
	clearMarks(t)
	if note := ApplyFromEnv(context.Background()); note != "" {
		t.Fatalf("ApplyFromEnv() = %q, want nothing without the mark", note)
	}
}

// clearMarks takes both marks out of this process's environment for the test.
func clearMarks(t *testing.T) {
	t.Helper()
	for _, key := range []string{domain.LadoLowPriorityEnv, domain.LadoCPULimitEnv} {
		t.Setenv(key, "")
		_ = os.Unsetenv(key)
	}
}

func TestApplyFromEnvRemovesAnUnknownMarkWithoutApplying(t *testing.T) {
	clearMarks(t)
	t.Setenv(domain.LadoLowPriorityEnv, "yes")
	if note := ApplyFromEnv(context.Background()); note != "" {
		t.Fatalf("ApplyFromEnv() = %q, want nothing for a value other than %q", note, domain.LadoLowPriorityOn)
	}
	if _, ok := os.LookupEnv(domain.LadoLowPriorityEnv); ok {
		t.Fatal("the mark is still in the environment")
	}
}

// A cap that is not a whole number of cores from 1 to the maximum is
// removed and asks for nothing.
func TestLadoApplyFromEnvRemovesAnInvalidCPULimit(t *testing.T) {
	for _, value := range []string{"", "0", "-1", "two", "1.5", "65"} {
		clearMarks(t)
		t.Setenv(domain.LadoCPULimitEnv, value)
		if note := ApplyFromEnv(context.Background()); note != "" {
			t.Fatalf("%q: ApplyFromEnv() = %q, want nothing", value, note)
		}
		if _, ok := os.LookupEnv(domain.LadoCPULimitEnv); ok {
			t.Fatalf("%q: the mark is still in the environment", value)
		}
	}
	if parseCPULimit("64") != 64 || parseCPULimit(" 2 ") != 2 {
		t.Fatal("parseCPULimit refuses a valid core count")
	}
}

func TestFailedReadsTheNote(t *testing.T) {
	if Failed("lado low priority: nice 10") {
		t.Fatal("a note without a failure reads as failed")
	}
	if !Failed("lado low priority: " + failure("nice", os.ErrPermission)) {
		t.Fatal("a failure note does not read as failed")
	}
}

// TestHelperProcess is not a test. The inheritance test runs the test binary
// again as a worker's parent (apply) and as the agent it starts (report).
func TestHelperProcess(t *testing.T) {
	switch os.Getenv(helperEnv) {
	case "apply":
		stubSystemdForTest()
		note := ApplyFromEnv(context.Background())
		child := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$")
		child.Env = append(os.Environ(), helperEnv+"=report")
		out, err := child.Output()
		if err != nil {
			os.Stdout.WriteString("child failed: " + err.Error())
			os.Exit(1)
		}
		os.Stdout.WriteString("note=" + note + "\n" + string(out))
		os.Exit(0)
	case "report":
		_, marked := os.LookupEnv(domain.LadoLowPriorityEnv)
		_, limitMarked := os.LookupEnv(domain.LadoCPULimitEnv)
		yes := map[bool]string{true: "yes", false: "no"}
		os.Stdout.WriteString("marked=" + yes[marked] + "\nlimitMarked=" + yes[limitMarked] + "\nlevel=" + currentLevel() + "\n")
		os.Exit(0)
	}
}

// TestTheAgentInheritsTheLowerPriorityWithoutTheMark runs a worker's parent
// with the mark and checks the process it starts afterwards: it runs at the
// lower priority and cannot see the mark. Without the mark nothing changes.
func TestTheAgentInheritsTheLowerPriorityWithoutTheMark(t *testing.T) {
	run := func(mark bool) map[string]string {
		t.Helper()
		if !mark {
			return runHelper(t)
		}
		return runHelper(t, domain.LadoLowPriorityEnv+"="+domain.LadoLowPriorityOn)
	}

	plain := run(false)
	if plain["note"] != "" || plain["marked"] != "no" || plain["level"] != currentLevel() {
		t.Fatalf("without the mark = %v, want no note and this process's level %s", plain, currentLevel())
	}
	lowered := run(true)
	if lowered["marked"] != "no" {
		t.Fatalf("the agent sees the mark: %v", lowered)
	}
	if !strings.HasPrefix(lowered["note"], "lado low priority: ") || Failed(lowered["note"]) {
		t.Fatalf("note = %q, want a priority note without failures", lowered["note"])
	}
	if !isLowered(lowered["level"]) {
		t.Fatalf("the agent runs at %s, want the lower priority (note %q)", lowered["level"], lowered["note"])
	}
}

// runHelper runs TestHelperProcess as a worker's parent with marks, in a
// process group of its own, and returns what it and the agent it started
// reported.
func runHelper(t *testing.T, marks ...string) map[string]string {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$")
	env := []string{helperEnv + "=apply"}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, domain.LadoLowPriorityEnv+"=") && !strings.HasPrefix(kv, domain.LadoCPULimitEnv+"=") &&
			!strings.HasPrefix(kv, helperEnv+"=") {
			env = append(env, kv)
		}
	}
	cmd.Env = append(env, marks...)
	// The helper lowers its whole process group; keep that away from the
	// test runner and the go tool.
	ownGroup(cmd)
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
	return got
}

// The cap's mark, alone or with the priority's, never reaches the agent, and
// the cap alone leaves the priority as it was.
func TestLadoTheAgentGetsNeitherMark(t *testing.T) {
	capped := runHelper(t, domain.LadoCPULimitEnv+"=2")
	if capped["marked"] != "no" || capped["limitMarked"] != "no" {
		t.Fatalf("the agent sees a mark: %v", capped)
	}
	if !strings.HasPrefix(capped["note"], "lado cpu limit: ") || !strings.Contains(capped["note"], "cpu limit 2") {
		t.Fatalf("note = %q, want a cap note", capped["note"])
	}
	if capped["level"] != currentLevel() {
		t.Fatalf("the agent runs at %s with the cap alone, want this process's %s", capped["level"], currentLevel())
	}
	both := runHelper(t, domain.LadoLowPriorityEnv+"="+domain.LadoLowPriorityOn, domain.LadoCPULimitEnv+"=2")
	if both["marked"] != "no" || both["limitMarked"] != "no" {
		t.Fatalf("the agent sees a mark: %v", both)
	}
	if !strings.HasPrefix(both["note"], "lado low priority: ") || !strings.Contains(both["note"], "cpu limit 2") || !isLowered(both["level"]) {
		t.Fatalf("both marks = %v, want the lower priority and the cap", both)
	}
	// A real job object may refuse a cap on a CI runner already in a job; the
	// unit tests in cpulimit_windows_test.go cover the calls.
	if runtime.GOOS != "windows" && (Failed(capped["note"]) || Failed(both["note"])) {
		t.Fatalf("notes %q and %q, want no failures", capped["note"], both["note"])
	}
}
