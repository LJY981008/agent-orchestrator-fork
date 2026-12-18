//go:build linux

package ladobrowser

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// startChild starts cmd in a process group of its own and stops the group
// when the test ends.
func startChild(t *testing.T, cmd *exec.Cmd) func() {
	t.Helper()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Skipf("cannot start %v: %v", cmd.Args, err)
	}
	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
	}
	t.Cleanup(stop)
	return stop
}

// waitAlive polls DefaultAlive until it reports want.
func waitAlive(t *testing.T, dir string, want bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, err := DefaultAlive(context.Background(), dir)
		if err != nil {
			t.Fatal(err)
		}
		if got == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("DefaultAlive(%s) = %v, want %v", dir, got, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestDefaultAliveSeesAProcessWorkingInTheFolder(t *testing.T) {
	dir := t.TempDir()
	inside := filepath.Join(dir, "t")
	if err := os.Mkdir(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	waitAlive(t, dir, false)
	cmd := exec.Command("sleep", "60")
	cmd.Dir = inside
	stop := startChild(t, cmd)
	waitAlive(t, dir, true)
	stop()
	waitAlive(t, dir, false)
}

func TestDefaultAliveSeesAProcessNamingTheFolder(t *testing.T) {
	dir := t.TempDir()
	// The shell keeps the folder in its command line ($0), as Chrome keeps
	// --user-data-dir; "; true" stops it from replacing itself with sleep.
	cmd := exec.Command("sh", "-c", "sleep 60; true", "--user-data-dir="+filepath.Join(dir, "t", "profile"))
	cmd.Dir = t.TempDir()
	stop := startChild(t, cmd)
	waitAlive(t, dir, true)
	stop()
	waitAlive(t, dir, false)
}

func TestDefaultAliveIgnoresASiblingWithTheSamePrefix(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "abc")
	sibling := filepath.Join(parent, "abcdef")
	for _, d := range []string{dir, sibling} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("sh", "-c", "sleep 60; true", sibling+"/t")
	cmd.Dir = sibling
	startChild(t, cmd)
	waitAlive(t, sibling, true)
	waitAlive(t, dir, false)
}

func TestMentions(t *testing.T) {
	for _, tc := range []struct {
		s    string
		want bool
	}{
		{"/data/lado/browser/abc", true},
		{"--user-data-dir=/data/lado/browser/abc/t/p", true},
		{"/data/lado/browser/abcdef", false},
		{"/data/lado/browser/abcdef /data/lado/browser/abc", true},
		{"/data/lado/browser", false},
		{"", false},
	} {
		if got := mentions(tc.s, "/data/lado/browser/abc"); got != tc.want {
			t.Errorf("mentions(%q) = %v, want %v", tc.s, got, tc.want)
		}
	}
}
