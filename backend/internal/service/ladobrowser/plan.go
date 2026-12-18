// Package ladobrowser runs the official Playwright agent CLI (playwright-core
// lib/tools/cli-client) for one LADO worker session in a browser of its own
// (issue #189). LaunchPlan works out the session's folder, environment and
// working folder; Prepare creates them; CheckArgs refuses the commands and
// flags that reach past the session; Sweeper closes and removes what ended
// sessions left. The CLI wrapper (ao lado browser) and the daemon's sweeper
// both call LaunchPlan, so the two can never disagree on where a session's
// sockets and registry live.
package ladobrowser

import (
	"path/filepath"
	"runtime"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// The environment the wrapper sets. Playwright 1.60.0 reads each of these;
// a version bump checks them again (docs/LJY-PRD/TDD.md, #189).
const (
	EnvDaemonSessionDir = "PLAYWRIGHT_DAEMON_SESSION_DIR"
	EnvSocketsDir       = "PLAYWRIGHT_SOCKETS_DIR"
	EnvOutputDir        = "PLAYWRIGHT_MCP_OUTPUT_DIR"
	EnvBrowsersPath     = "PLAYWRIGHT_BROWSERS_PATH"
	EnvBrowser          = "PLAYWRIGHT_MCP_BROWSER"
	EnvGlobalConfig     = "PWTEST_CLI_GLOBAL_CONFIG"
	EnvServerRegistry   = "PLAYWRIGHT_SERVER_REGISTRY"
)

// The session folder's parts.
const (
	workspaceMarker = ".playwright" // findWorkspaceDir stops here: the session folder is the workspace
	configFile      = "cli.config.json"
	daemonSub       = "d"
	socketsSub      = "s"
	tempSub         = "t"
	outputSub       = "out"
	registrySub     = "r"
	globalSub       = "g" // never created: the global config's folder stays empty
	sessionFile     = "session"
)

// MaxSocketPath is the longest socket path LaunchPlan accepts on POSIX. Unix
// socket paths stop at 104 (macOS) to 108 (Linux) bytes with the closing NUL;
// a longer one makes Playwright fail to listen and Chrome abort, so the
// wrapper refuses first. Chrome's singleton socket is the longest (session
// folder + 48), so the data folder may hold at most 26 characters.
const MaxSocketPath = 100

// MaxSessionName is the longest -s name CheckArgs accepts; MaxSocketPath
// counts with it.
const MaxSessionName = 16

// workspaceHashLen is the hex length of the workspace hash in a CLI socket
// name (registry.js workspaceDirHash).
const workspaceHashLen = 16

// chromeSingleton is what Chromium (and so chrome-for-testing) adds under
// TMPDIR for its singleton socket. Google Chrome's ".com.google.Chrome."
// prefix is shorter. Measured with Chrome 148 on Linux: a singleton path of
// 112 characters or more aborts the browser (TDD #189).
const chromeSingleton = "/.org.chromium.Chromium.XXXXXX/SingletonSocket"

var (
	// ErrNoSession is returned when the data folder or session id is empty.
	ErrNoSession = errors.New("the LADO browser needs AO's data folder and a session id")
	// ErrPathTooLong is returned when a socket under the session folder
	// would pass MaxSocketPath.
	ErrPathTooLong = errors.New("AO's data folder path is too long for the browser's sockets: set AO_DATA_DIR to a shorter path")
)

// Plan is how one session's browser runs: the session folder, the working
// folder, the whole environment and the node arguments before the
// Playwright command.
type Plan struct {
	SessionID string
	Dir       string
	Cwd       string
	Env       []string
	NodeArgs  []string
}

// CLIScript is the Playwright CLI entry point under dataDir's tools folder.
func CLIScript(dataDir string) string {
	dir := domain.LadoBrowserPlaywrightDir(dataDir)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "node_modules", "playwright-core", "lib", "tools", "cli-client", "cli.js")
}

// LaunchPlan works out sessionID's browser plan under dataDir from the
// caller's environment. It removes every inherited PLAYWRIGHT_ and PWTEST_
// variable, and TMPDIR, TMP and TEMP, then sets its own. It touches no file.
func LaunchPlan(dataDir, sessionID string, environ []string) (Plan, error) {
	return launchPlan(dataDir, sessionID, environ, runtime.GOOS)
}

func launchPlan(dataDir, sessionID string, environ []string, goos string) (Plan, error) {
	id := domain.SessionID(strings.TrimSpace(sessionID))
	dir := domain.LadoBrowserSessionDir(dataDir, id)
	if dir == "" {
		return Plan{}, ErrNoSession
	}
	if goos != "windows" {
		if p := longestSocketPath(dir); len(p) > MaxSocketPath {
			return Plan{}, errors.Errorf("%w (%d characters at %s)", ErrPathTooLong, len(p), p)
		}
	}
	plan := planForDir(dataDir, dir, environ)
	plan.SessionID = string(id)
	return plan, nil
}

// planForDir is LaunchPlan for a session folder already known, as the
// sweeper finds them.
func planForDir(dataDir, dir string, environ []string) Plan {
	env := make([]string, 0, len(environ)+12)
	for _, kv := range environ {
		if !inheritable(kv) {
			continue
		}
		env = append(env, kv)
	}
	tmp := filepath.Join(dir, tempSub)
	env = append(env,
		EnvDaemonSessionDir+"="+filepath.Join(dir, daemonSub),
		EnvSocketsDir+"="+filepath.Join(dir, socketsSub),
		EnvOutputDir+"="+filepath.Join(dir, outputSub),
		EnvServerRegistry+"="+filepath.Join(dir, registrySub),
		EnvGlobalConfig+"="+filepath.Join(dir, globalSub),
		EnvBrowsersPath+"="+domain.LadoBrowserBrowsersPath(dataDir),
		EnvBrowser+"=chromium",
		"TMPDIR="+tmp,
		"TMP="+tmp,
		"TEMP="+tmp,
	)
	return Plan{Dir: dir, Cwd: dir, Env: env, NodeArgs: []string{CLIScript(dataDir)}}
}

// inheritable reports whether the wrapper passes kv on. Names compare
// without case, as Windows reads them.
func inheritable(kv string) bool {
	name, _, _ := strings.Cut(kv, "=")
	upper := strings.ToUpper(name)
	if strings.HasPrefix(upper, "PLAYWRIGHT_") || strings.HasPrefix(upper, "PWTEST_") {
		return false
	}
	switch upper {
	case "TMPDIR", "TMP", "TEMP", "":
		return false
	}
	return true
}

// longestSocketPath is the longest socket path a session under dir can make
// on POSIX: Playwright's CLI socket for a MaxSessionName name, its browser
// socket, and Chrome's singleton socket under TMPDIR.
func longestSocketPath(dir string) string {
	paths := []string{
		filepath.Join(dir, socketsSub, "cli", strings.Repeat("0", workspaceHashLen)+"-"+strings.Repeat("n", MaxSessionName)+".sock"),
		filepath.Join(dir, socketsSub, "browser", strings.Repeat("0", 14)+".sock"),
		filepath.Join(dir, tempSub) + chromeSingleton,
	}
	longest := ""
	for _, p := range paths {
		if len(p) > len(longest) {
			longest = p
		}
	}
	return longest
}
