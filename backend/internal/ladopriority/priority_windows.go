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

// apply puts this process in the below-normal priority class. Child
// processes inherit it, and it needs no administrator rights. A process
// already below normal is left alone.
func apply(context.Context) []string {
	process := windows.CurrentProcess()
	if class, err := getPriorityClass(process); err == nil &&
		(class == windows.BELOW_NORMAL_PRIORITY_CLASS || class == windows.IDLE_PRIORITY_CLASS) {
		return []string{"priority class already below normal"}
	}
	if err := setPriorityClass(process, windows.BELOW_NORMAL_PRIORITY_CLASS); err != nil {
		return []string{failure("priority class", err)}
	}
	return []string{"priority class below normal"}
}
