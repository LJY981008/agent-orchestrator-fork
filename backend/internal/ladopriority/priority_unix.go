//go:build !windows

package ladopriority

import (
	"context"
	"fmt"

	"golang.org/x/sys/unix"
)

// getpriority and setpriority are replaced in tests.
var (
	getpriority = unix.Getpriority
	setpriority = unix.Setpriority
)

// apply lowers the group's nice level when opts.low asks for it, and moves
// this process into its own systemd scope, in WorkerSlice when opts.low asks
// for it and with a CPU quota when opts.cpuLimit does (moveToScope).
func apply(ctx context.Context, opts options) []string {
	var notes []string
	if opts.low {
		notes = append(notes, lowerNice())
	}
	if note := moveToScope(ctx, opts); note != "" {
		notes = append(notes, note)
	}
	return notes
}

// lowerNice sets the whole process group to Nice. Linux's PRIO_PROCESS only
// reaches the calling thread, which for a Go program is not every thread that
// will run code or start a child; PRIO_PGRP reaches every thread of every
// process in the group. The chat host leads its own session, and the terminal
// supervisor's group is the worker's terminal window, so the group is the
// worker's own. A group already at Nice or lower is left alone.
func lowerNice() string {
	if raw, err := getpriority(unix.PRIO_PGRP, 0); err == nil && niceFromGetpriority(raw) >= Nice {
		return fmt.Sprintf("nice already %d", niceFromGetpriority(raw))
	}
	if err := setpriority(unix.PRIO_PGRP, 0, Nice); err != nil {
		return failure("nice", err)
	}
	return fmt.Sprintf("nice %d", Nice)
}
