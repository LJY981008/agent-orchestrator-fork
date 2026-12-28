//go:build windows

package ladopriority

import (
	"context"

	"golang.org/x/sys/windows"
)

// getPriorityClass and setPriorityClass are replaced in tests.
var (
	getPriorityClass = windows.GetPriorityClass
	setPriorityClass = windows.SetPriorityClass
)

// apply puts this process in the below-normal priority class when opts.low
// asks for it, and caps its CPU when opts.cpuLimit does (capCPU).
func apply(_ context.Context, opts options) []string {
	var notes []string
	if opts.low {
		notes = append(notes, lowerPriorityClass())
	}
	if opts.cpuLimit > 0 {
		notes = append(notes, capCPU(opts.cpuLimit))
	}
	return notes
}

// lowerPriorityClass puts this process in the below-normal priority class.
// Child processes inherit it, and it needs no administrator rights. A process
// already below normal is left alone.
func lowerPriorityClass() string {
	process := windows.CurrentProcess()
	if class, err := getPriorityClass(process); err == nil &&
		(class == windows.BELOW_NORMAL_PRIORITY_CLASS || class == windows.IDLE_PRIORITY_CLASS) {
		return "priority class already below normal"
	}
	if err := setPriorityClass(process, windows.BELOW_NORMAL_PRIORITY_CLASS); err != nil {
		return failure("priority class", err)
	}
	return "priority class below normal"
}
