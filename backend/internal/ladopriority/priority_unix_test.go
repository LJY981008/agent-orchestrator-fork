//go:build !windows

package ladopriority

import (
	"os/exec"
	"strconv"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

func currentLevel() string {
	raw, err := unix.Getpriority(unix.PRIO_PROCESS, 0)
	if err != nil {
		return "error " + err.Error()
	}
	return strconv.Itoa(niceFromGetpriority(raw))
}

func isLowered(level string) bool {
	nice, err := strconv.Atoi(level)
	return err == nil && nice >= Nice
}

func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func stubPriority(t *testing.T, current int, setErr error) *[]int {
	t.Helper()
	oldGet, oldSet := getpriority, setpriority
	t.Cleanup(func() { getpriority, setpriority = oldGet, oldSet })
	var set []int
	getpriority = func(which, who int) (int, error) {
		if which != unix.PRIO_PGRP || who != 0 {
			t.Errorf("getpriority(%d, %d), want the calling process group", which, who)
		}
		// Hand back the raw value the system call would.
		for raw := -40; raw <= 40; raw++ {
			if niceFromGetpriority(raw) == current {
				return raw, nil
			}
		}
		t.Fatalf("no raw value for nice %d", current)
		return 0, nil
	}
	setpriority = func(which, who, prio int) error {
		if which != unix.PRIO_PGRP || who != 0 {
			t.Errorf("setpriority(%d, %d), want the calling process group", which, who)
		}
		set = append(set, prio)
		return setErr
	}
	return &set
}

func TestLowerNiceSetsTheGroupToTen(t *testing.T) {
	set := stubPriority(t, 0, nil)
	if note := lowerNice(); note != "nice 10" {
		t.Fatalf("lowerNice() = %q", note)
	}
	if len(*set) != 1 || (*set)[0] != Nice {
		t.Fatalf("setpriority calls %v, want one to %d", *set, Nice)
	}
}

func TestLowerNiceLeavesALowerGroupAlone(t *testing.T) {
	set := stubPriority(t, 15, nil)
	if note := lowerNice(); note != "nice already 15" {
		t.Fatalf("lowerNice() = %q", note)
	}
	if len(*set) != 0 {
		t.Fatalf("setpriority calls %v, want none", *set)
	}
}

func TestLowerNiceReportsAFailure(t *testing.T) {
	stubPriority(t, 0, unix.EPERM)
	if note := lowerNice(); !Failed(note) {
		t.Fatalf("lowerNice() = %q, want a failure note", note)
	}
}
