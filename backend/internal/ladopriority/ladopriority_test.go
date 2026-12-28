package ladopriority

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

const helperEnv = "AO_LADOPRIORITY_TEST_HELPER"

func TestApplyFromEnvWithoutTheMarkDoesNothing(t *testing.T) {
	t.Setenv(domain.LadoLowPriorityEnv, "")
	_ = os.Unsetenv(domain.LadoLowPriorityEnv)
	if note := ApplyFromEnv(context.Background()); note != "" {
		t.Fatalf("ApplyFromEnv() = %q, want nothing without the mark", note)
	}
}

func TestApplyFromEnvRemovesAnUnknownMarkWithoutApplying(t *testing.T) {
	t.Setenv(domain.LadoLowPriorityEnv, "yes")
	if note := ApplyFromEnv(context.Background()); note != "" {
		t.Fatalf("ApplyFromEnv() = %q, want nothing for a value other than %q", note, domain.LadoLowPriorityOn)
	}
	if _, ok := os.LookupEnv(domain.LadoLowPriorityEnv); ok {
		t.Fatal("the mark is still in the environment")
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
		os.Stdout.WriteString("marked=" + map[bool]string{true: "yes", false: "no"}[marked] + "\nlevel=" + currentLevel() + "\n")
		os.Exit(0)
	}
}

// TestTheAgentInheritsTheLowerPriorityWithoutTheMark runs a worker's parent
// with the mark and checks the process it starts afterwards: it runs at the
// lower priority and cannot see the mark. Without the mark nothing changes.
func TestTheAgentInheritsTheLowerPriorityWithoutTheMark(t *testing.T) {
	run := func(mark bool) map[string]string {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$")
		env := []string{helperEnv + "=apply"}
		for _, kv := range os.Environ() {
			if !strings.HasPrefix(kv, domain.LadoLowPriorityEnv+"=") && !strings.HasPrefix(kv, helperEnv+"=") {
				env = append(env, kv)
			}
		}
		if mark {
			env = append(env, domain.LadoLowPriorityEnv+"="+domain.LadoLowPriorityOn)
		}
		cmd.Env = env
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
