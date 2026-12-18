//go:build linux

package ladobrowser

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// procRoot is where Linux lists its processes.
const procRoot = "/proc"

// DefaultAlive reports whether a process uses dir: one whose command line
// names dir or a path inside it (Chrome's --user-data-dir under the
// session's TMPDIR) or whose working folder is dir or inside it
// (Playwright's CLI daemon). Processes it cannot read, such as another
// user's, do not count.
func DefaultAlive(ctx context.Context, dir string) (bool, error) {
	return aliveIn(ctx, procRoot, dir)
}

func aliveIn(ctx context.Context, proc, dir string) (bool, error) {
	dir = filepath.Clean(dir)
	entries, err := os.ReadDir(proc)
	if err != nil {
		return false, errors.Errorf("list processes: %w", err)
	}
	self := strconv.Itoa(os.Getpid())
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		pid := e.Name()
		if pid == self || !isDigits(pid) {
			continue
		}
		if cwd, err := os.Readlink(filepath.Join(proc, pid, "cwd")); err == nil && within(dir, cwd) {
			return true, nil
		}
		cmdline, err := os.ReadFile(filepath.Join(proc, pid, "cmdline"))
		if err != nil {
			continue
		}
		for _, arg := range strings.Split(string(cmdline), "\x00") {
			if mentions(arg, dir) {
				return true, nil
			}
		}
	}
	return false, nil
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// within reports whether p is dir or inside it.
func within(dir, p string) bool {
	p = filepath.Clean(p)
	return p == dir || strings.HasPrefix(p, dir+string(filepath.Separator))
}

// mentions reports whether s names dir or a path inside it.
func mentions(s, dir string) bool {
	for i := 0; ; {
		j := strings.Index(s[i:], dir)
		if j < 0 {
			return false
		}
		end := i + j + len(dir)
		if end == len(s) || s[end] == '/' {
			return true
		}
		i += j + 1
	}
}
