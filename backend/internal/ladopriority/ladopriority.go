// Package ladopriority lowers the CPU priority of a process LADO started a
// worker under (issue #248) and caps the CPU it may use (issue #257). The
// chat host and the terminal supervisor call ApplyFromEnv before they start
// the agent, so the agent and every build, test and server it runs inherit
// the lower priority and the cap, and the desktop stays responsive while
// workers fill the CPU.
//
// The daemon asks for them with domain.LadoLowPriorityEnv and
// domain.LadoCPULimitEnv in the process's environment. Either works without
// the other. ApplyFromEnv removes both marks before it does anything else, so
// the agent and its descendants never see them and a daemon a worker starts
// for a test does not lower or cap its own sessions.
package ladopriority

import (
	"context"
	"os"
	"strconv"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// Nice is the niceness Unix workers run at. It is fixed: the setting is on or
// off, since a degree would mean different things on each OS.
const Nice = 10

// failedMark is in a note whenever a step did not apply.
const failedMark = " failed: "

// options says what ApplyFromEnv was asked for.
type options struct {
	// low lowers the priority (domain.LadoLowPriorityEnv).
	low bool
	// cpuLimit caps the CPU to this many cores; 0 leaves it uncapped
	// (domain.LadoCPULimitEnv).
	cpuLimit int
}

// ApplyFromEnv lowers this process's priority and caps its CPU as the marks
// ask, after it removes both marks from the environment. It returns one line
// saying what it did, or "" when no mark asked for anything. It never fails:
// a step that cannot apply is reported in the note and the process starts as
// it would have.
func ApplyFromEnv(ctx context.Context) string {
	low, lowSet := os.LookupEnv(domain.LadoLowPriorityEnv)
	limit, limitSet := os.LookupEnv(domain.LadoCPULimitEnv)
	if !lowSet && !limitSet {
		return ""
	}
	_ = os.Unsetenv(domain.LadoLowPriorityEnv)
	_ = os.Unsetenv(domain.LadoCPULimitEnv)
	opts := options{low: lowSet && low == domain.LadoLowPriorityOn, cpuLimit: parseCPULimit(limit)}
	if !opts.low && opts.cpuLimit == 0 {
		return ""
	}
	prefix := "lado low priority: "
	if !opts.low {
		prefix = "lado cpu limit: "
	}
	return prefix + strings.Join(apply(ctx, opts), "; ")
}

// parseCPULimit reads the cap's core count. Anything but a whole number from
// 1 to domain.LadoMaxWorkerCPULimit leaves the CPU uncapped.
func parseCPULimit(value string) int {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || n < 1 || n > domain.LadoMaxWorkerCPULimit {
		return 0
	}
	return n
}

// Failed reports whether a note from ApplyFromEnv says a step did not apply.
func Failed(note string) bool {
	return strings.Contains(note, failedMark)
}

func failure(step string, err error) string {
	return step + failedMark + strings.TrimSpace(err.Error())
}
