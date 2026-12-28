//go:build !windows

package cli

import (
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ladopriority"
)

const ladoSuperviseHelperEnv = "AO_TEST_LADO_SUPERVISE_HELPER"

// TestLadoSuperviseHelper is not a test: it runs `ao agent-process supervise`
// in a process of its own, because the supervisor lowers its whole process
// group and must not lower the test runner.
func TestLadoSuperviseHelper(t *testing.T) {
	if os.Getenv(ladoSuperviseHelperEnv) != "1" {
		return
	}
	out, _, err := executeCLI(t, Deps{In: strings.NewReader(""), ProcessAlive: func(int) bool { return true }},
		"agent-process", "supervise", "--session", "ao-7", "--launch", "launch-3", "--",
		"sh", "-c", `printf '%s %s' "$(ps -o ni= -p $$ | tr -d ' ')" "${`+domain.LadoLowPriorityEnv+`-unset}"`)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = os.Stdout.WriteString("\nAGENT=" + out + "\n")
}

// TestAgentProcessSuperviseLowersALadoWorker checks what the agent a
// supervisor starts sees: with the mark it runs at the lower nice and cannot
// read the mark; without it nothing changes.
func TestAgentProcessSuperviseLowersALadoWorker(t *testing.T) {
	cfg := setConfigEnv(t)
	srv, _ := activityServer(t, http.StatusOK, `{"ok":true}`)
	writeRunFileFor(t, cfg, srv)
	run := func(mark bool) (nice int, seen string) {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^TestLadoSuperviseHelper$")
		env := []string{ladoSuperviseHelperEnv + "=1"}
		for _, kv := range os.Environ() {
			if !strings.HasPrefix(kv, domain.LadoLowPriorityEnv+"=") {
				env = append(env, kv)
			}
		}
		if mark {
			env = append(env, domain.LadoLowPriorityEnv+"="+domain.LadoLowPriorityOn)
		}
		cmd.Env = env
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("helper: %v\n%s", err, out)
		}
		_, agent, ok := strings.Cut(string(out), "\nAGENT=")
		if !ok {
			t.Fatalf("helper output %q has no agent report", out)
		}
		niceText, seen, _ := strings.Cut(strings.SplitN(agent, "\n", 2)[0], " ")
		nice, err = strconv.Atoi(niceText)
		if err != nil {
			t.Fatalf("agent report %q: %v", agent, err)
		}
		return nice, seen
	}

	before, seen := run(false)
	if seen != "unset" {
		t.Fatalf("the agent saw %q without a mark", seen)
	}
	after, seen := run(true)
	if seen != "unset" {
		t.Fatalf("the agent saw the mark %q", seen)
	}
	if after < ladopriority.Nice || (before < ladopriority.Nice && after == before) {
		t.Fatalf("agent nice %d with the mark (%d without), want at least %d", after, before, ladopriority.Nice)
	}
}
