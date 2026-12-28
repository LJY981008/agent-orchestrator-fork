// Package ladopriority lowers the CPU priority of a process LADO started a
// worker under (issue #248). The chat host and the terminal supervisor call
// ApplyFromEnv before they start the agent, so the agent and every build,
// test and server it runs inherit the lower priority and the desktop stays
// responsive while workers fill the CPU.
//
// The daemon asks for it with domain.LadoLowPriorityEnv in the process's
// environment. ApplyFromEnv removes the mark before it does anything else, so
// the agent and its descendants never see it and a daemon a worker starts for
// a test does not lower its own sessions.
package ladopriority

import (
	"context"
	"os"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// Nice is the niceness Unix workers run at. It is fixed: the setting is on or
// off, since a degree would mean different things on each OS.
const Nice = 10

// failedMark is in a note whenever a step did not apply.
const failedMark = " failed: "

// ApplyFromEnv lowers this process's priority when the mark is set, after it
// removes the mark from the environment. It returns one line saying what it
// did, or "" when there was no mark. It never fails: a step that cannot apply
// is reported in the note and the process starts as it would have.
func ApplyFromEnv(ctx context.Context) string {
	value, ok := os.LookupEnv(domain.LadoLowPriorityEnv)
	if !ok {
		return ""
	}
	_ = os.Unsetenv(domain.LadoLowPriorityEnv)
	if value != domain.LadoLowPriorityOn {
		return ""
	}
	return "lado low priority: " + strings.Join(apply(ctx), "; ")
}

// Failed reports whether a note from ApplyFromEnv says a step did not apply.
func Failed(note string) bool {
	return strings.Contains(note, failedMark)
}

func failure(step string, err error) string {
	return step + failedMark + strings.TrimSpace(err.Error())
}
