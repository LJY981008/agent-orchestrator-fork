package ladobrowser

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// shortTempDir is a temporary data folder short enough for the POSIX socket
// limit: t.TempDir's names are too long for it. Windows has no such limit.
func shortTempDir(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		return t.TempDir()
	}
	dir, err := os.MkdirTemp("/tmp", "lb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func envMap(t *testing.T, env []string) map[string]string {
	t.Helper()
	m := map[string]string{}
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			t.Fatalf("env entry %q has no '='", kv)
		}
		if _, dup := m[k]; dup {
			t.Fatalf("env name %s appears twice", k)
		}
		m[k] = v
	}
	return m
}

func TestLaunchPlanIsolatesTheSession(t *testing.T) {
	data := filepath.Join(shortTempDir(t), "data")
	environ := []string{
		"HOME=/home/someone",
		"PATH=/usr/bin",
		"PLAYWRIGHT_CLI_SESSION=other",
		"PLAYWRIGHT_CLI_VERSION_FOR_TEST=9.9.9",
		"PLAYWRIGHT_MCP_USER_DATA_DIR=/home/someone/.config/google-chrome",
		"PLAYWRIGHT_DAEMON_SESSION_DIR=/elsewhere",
		"PLAYWRIGHT_BROWSERS_PATH=/elsewhere/browsers",
		"PWTEST_X=1",
		"PWTEST_CLI_GLOBAL_CONFIG=/home/someone",
		"Playwright_Mixed_Case=1",
		"TMPDIR=/tmp",
		"TMP=/tmp",
		"TEMP=/tmp",
	}
	plan, err := LaunchPlan(data, "session-1", environ)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(data, "lado", "browser", domain.LadoBrowserSessionKey("session-1"))
	if plan.Dir != dir || plan.Cwd != dir {
		t.Fatalf("dir %q cwd %q, want both %q", plan.Dir, plan.Cwd, dir)
	}
	if plan.SessionID != "session-1" {
		t.Fatalf("session id %q", plan.SessionID)
	}
	env := envMap(t, plan.Env)
	want := map[string]string{
		"HOME":                          "/home/someone",
		"PATH":                          "/usr/bin",
		"PLAYWRIGHT_DAEMON_SESSION_DIR": filepath.Join(dir, "d"),
		"PLAYWRIGHT_SOCKETS_DIR":        filepath.Join(dir, "s"),
		"PLAYWRIGHT_MCP_OUTPUT_DIR":     filepath.Join(dir, "out"),
		"PLAYWRIGHT_SERVER_REGISTRY":    filepath.Join(dir, "r"),
		"PWTEST_CLI_GLOBAL_CONFIG":      filepath.Join(dir, "g"),
		"PLAYWRIGHT_BROWSERS_PATH":      filepath.Join(data, "lado", "tools", "ms-playwright"),
		"PLAYWRIGHT_MCP_BROWSER":        "chromium",
		"TMPDIR":                        filepath.Join(dir, "t"),
		"TMP":                           filepath.Join(dir, "t"),
		"TEMP":                          filepath.Join(dir, "t"),
	}
	if len(env) != len(want) {
		t.Fatalf("env = %v, want exactly %v", env, want)
	}
	for k, v := range want {
		if env[k] != v {
			t.Errorf("%s = %q, want %q", k, env[k], v)
		}
	}
	for _, k := range []string{"PLAYWRIGHT_DAEMON_SESSION_DIR", "PLAYWRIGHT_SOCKETS_DIR", "PLAYWRIGHT_MCP_OUTPUT_DIR", "TMPDIR", "TMP", "TEMP", "PWTEST_CLI_GLOBAL_CONFIG"} {
		if !strings.HasPrefix(env[k], dir+string(filepath.Separator)) {
			t.Errorf("%s = %q is not under the session folder %q", k, env[k], dir)
		}
	}
	wantScript := filepath.Join(data, "lado", "tools", "playwright", domain.LadoBrowserPlaywrightVersion, "node_modules", "playwright-core", "lib", "tools", "cli-client", "cli.js")
	if len(plan.NodeArgs) != 1 || plan.NodeArgs[0] != wantScript {
		t.Fatalf("node args %v, want [%s]", plan.NodeArgs, wantScript)
	}
	// LaunchPlan touches no file.
	if _, err := os.Stat(data); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("LaunchPlan created %s: %v", data, err)
	}
}

func TestLaunchPlanSeparatesSessions(t *testing.T) {
	data := shortTempDir(t)
	a, err := LaunchPlan(data, "session-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := LaunchPlan(data, "session-b", nil)
	if err != nil {
		t.Fatal(err)
	}
	if a.Dir == b.Dir || strings.HasPrefix(a.Dir, b.Dir+string(filepath.Separator)) || strings.HasPrefix(b.Dir, a.Dir+string(filepath.Separator)) {
		t.Fatalf("session folders overlap: %q and %q", a.Dir, b.Dir)
	}
	ea, eb := envMap(t, a.Env), envMap(t, b.Env)
	for _, k := range []string{"PLAYWRIGHT_DAEMON_SESSION_DIR", "PLAYWRIGHT_SOCKETS_DIR", "TMPDIR", "PLAYWRIGHT_MCP_OUTPUT_DIR"} {
		if ea[k] == eb[k] {
			t.Errorf("%s is shared: %q", k, ea[k])
		}
	}
	// Both share only the downloaded browsers.
	if ea["PLAYWRIGHT_BROWSERS_PATH"] != eb["PLAYWRIGHT_BROWSERS_PATH"] {
		t.Errorf("browsers path differs")
	}
}

func TestLaunchPlanRefusesEmptyInput(t *testing.T) {
	for _, tc := range []struct{ data, id string }{{"", "s"}, {"/data", ""}, {"/data", "  "}} {
		if _, err := LaunchPlan(tc.data, tc.id, nil); !errors.Is(err, ErrNoSession) {
			t.Errorf("LaunchPlan(%q, %q) = %v, want ErrNoSession", tc.data, tc.id, err)
		}
	}
}

// dataDirOfLen is an absolute path of exactly n characters.
func dataDirOfLen(n int) string {
	return "/" + strings.Repeat("a", n-1)
}

func TestLaunchPlanKeepsSocketPathsShort(t *testing.T) {
	// The session folder adds 26 characters to the data folder and Chrome's
	// singleton socket under TMPDIR adds 48 more, the longest of the three.
	longestOK := MaxSocketPath - 74
	for _, data := range []string{"/home/code/.ao/data", "/Users/someone/.ao/data", dataDirOfLen(longestOK)} {
		plan, err := launchPlan(data, "session-1", nil, "linux")
		if err != nil {
			t.Fatalf("data %q (%d): %v", data, len(data), err)
		}
		if p := longestSocketPath(plan.Dir); len(p) > MaxSocketPath {
			t.Fatalf("data %q: socket path %q is %d characters", data, p, len(p))
		}
		cli := filepath.Join(plan.Dir, "s", "cli", strings.Repeat("0", 16)+"-"+strings.Repeat("n", MaxSessionName)+".sock")
		if len(cli) > MaxSocketPath {
			t.Fatalf("CLI socket %q is %d characters", cli, len(cli))
		}
	}
	long := dataDirOfLen(longestOK + 1)
	if _, err := launchPlan(long, "session-1", nil, "linux"); !errors.Is(err, ErrPathTooLong) {
		t.Fatalf("data of %d characters: %v, want ErrPathTooLong", len(long), err)
	}
	if _, err := launchPlan(long, "session-1", nil, "darwin"); !errors.Is(err, ErrPathTooLong) {
		t.Fatalf("darwin: %v, want ErrPathTooLong", err)
	}
	// Windows uses named pipes, which have no such limit.
	if _, err := launchPlan(long, "session-1", nil, "windows"); err != nil {
		t.Fatalf("windows: %v", err)
	}
}
