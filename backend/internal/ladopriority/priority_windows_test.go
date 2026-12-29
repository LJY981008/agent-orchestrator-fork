//go:build windows

package ladopriority

import (
	"context"
	"errors"
	"os/exec"
	"strconv"
	"testing"

	"golang.org/x/sys/windows"
)

func currentLevel() string {
	class, err := windows.GetPriorityClass(windows.CurrentProcess())
	if err != nil {
		return "error " + err.Error()
	}
	return strconv.FormatUint(uint64(class), 16)
}

func isLowered(level string) bool {
	return level == strconv.FormatUint(windows.BELOW_NORMAL_PRIORITY_CLASS, 16) ||
		level == strconv.FormatUint(windows.IDLE_PRIORITY_CLASS, 16)
}

// ownGroup does nothing: the priority class belongs to the helper process.
func ownGroup(*exec.Cmd) {}

func stubClass(t *testing.T, current uint32, setErr error) *[]uint32 {
	t.Helper()
	oldGet, oldSet := getPriorityClass, setPriorityClass
	t.Cleanup(func() { getPriorityClass, setPriorityClass = oldGet, oldSet })
	var set []uint32
	getPriorityClass = func(windows.Handle) (uint32, error) { return current, nil }
	setPriorityClass = func(_ windows.Handle, class uint32) error {
		set = append(set, class)
		return setErr
	}
	return &set
}

func TestApplySetsBelowNormal(t *testing.T) {
	set := stubClass(t, windows.NORMAL_PRIORITY_CLASS, nil)
	if notes := apply(context.Background(), options{low: true}); len(notes) != 1 || notes[0] != "priority class below normal" {
		t.Fatalf("apply() = %v", notes)
	}
	if len(*set) != 1 || (*set)[0] != windows.BELOW_NORMAL_PRIORITY_CLASS {
		t.Fatalf("SetPriorityClass calls %v", *set)
	}
}

func TestApplyLeavesAnIdleProcessAlone(t *testing.T) {
	set := stubClass(t, windows.IDLE_PRIORITY_CLASS, nil)
	if notes := apply(context.Background(), options{low: true}); len(notes) != 1 || Failed(notes[0]) {
		t.Fatalf("apply() = %v", notes)
	}
	if len(*set) != 0 {
		t.Fatalf("SetPriorityClass calls %v, want none", *set)
	}
}

func TestApplyReportsAFailure(t *testing.T) {
	stubClass(t, windows.NORMAL_PRIORITY_CLASS, errors.New("access denied"))
	if notes := apply(context.Background(), options{low: true}); len(notes) != 1 || !Failed(notes[0]) {
		t.Fatalf("apply() = %v, want a failure note", notes)
	}
}
