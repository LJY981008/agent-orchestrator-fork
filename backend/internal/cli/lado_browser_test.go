package cli

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladobrowser"
)

// ladoBrowserDataDir is a data folder short enough for the browser's POSIX
// socket limit: t.TempDir's names are too long for it.
func ladoBrowserDataDir(t *testing.T) string {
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

// ladoBrowserCalls replaces the program runner for one test and records
// each call; answer, when set, decides the exit code.
func ladoBrowserCalls(t *testing.T, answer func(ladoBrowserCall) int) *[]ladoBrowserCall {
	t.Helper()
	calls := &[]ladoBrowserCall{}
	saved := ladoBrowserRun
	ladoBrowserRun = func(_ context.Context, call ladoBrowserCall) (int, error) {
		*calls = append(*calls, call)
		if answer != nil {
			return answer(call), nil
		}
		return 0, nil
	}
	t.Cleanup(func() { ladoBrowserRun = saved })
	return calls
}

// ladoBrowserWorker sets up a LADO worker session the browser is on for,
// with the Playwright CLI installed, and returns the data folder.
func ladoBrowserWorker(t *testing.T) string {
	t.Helper()
	data := ladoBrowserDataDir(t)
	t.Setenv(domain.LadoBrowserEnv, "1")
	t.Setenv("AO_SESSION_ID", "lado-worker-1")
	t.Setenv("AO_DATA_DIR", data)
	t.Setenv("CODEX_SANDBOX", "")
	t.Setenv("CODEX_SANDBOX_NETWORK_DISABLED", "")
	script := ladobrowser.CLIScript(data)
	if err := os.MkdirAll(filepath.Dir(script), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte("// fake\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return data
}

func ladoBrowserDeps() Deps {
	return Deps{LookPath: func(name string) (string, error) { return "/usr/bin/" + name, nil }}
}

// A Playwright command runs node with the plan LaunchPlan works out: its
// environment, the session folder as the working folder, and the arguments
// as they came, flags included.
func TestLadoBrowserRunsThePlaywrightCLIWithTheLaunchPlan(t *testing.T) {
	data := ladoBrowserWorker(t)
	t.Setenv("PLAYWRIGHT_CLI_SESSION", "someone-else")
	calls := ladoBrowserCalls(t, nil)
	_, errOut, err := executeCLI(t, ladoBrowserDeps(), "lado", "browser", "screenshot", "--filename", "/abs/x.png", "--full-page")
	if err != nil {
		t.Fatalf("screenshot: %v\nstderr=%s", err, errOut)
	}
	if len(*calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(*calls))
	}
	plan, err := ladobrowser.LaunchPlan(data, "lado-worker-1", os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	call := (*calls)[0]
	if call.Name != "/usr/bin/node" {
		t.Fatalf("program = %q", call.Name)
	}
	wantArgs := []string{ladobrowser.CLIScript(data), "screenshot", "--filename", "/abs/x.png", "--full-page"}
	if !reflect.DeepEqual(call.Args, wantArgs) {
		t.Fatalf("args = %q, want %q", call.Args, wantArgs)
	}
	if call.Dir != plan.Cwd || !reflect.DeepEqual(call.Env, plan.Env) {
		t.Fatalf("dir %q env %q, want %q %q", call.Dir, call.Env, plan.Cwd, plan.Env)
	}
	for _, kv := range call.Env {
		if strings.HasPrefix(kv, "PLAYWRIGHT_CLI_SESSION=") {
			t.Fatalf("an inherited %s reached the CLI", kv)
		}
	}
	if _, err := os.Stat(filepath.Join(plan.Dir, ".playwright")); err != nil {
		t.Fatalf("the session folder was not prepared: %v", err)
	}
}

// Without the role mark, the session id or the data folder, node never runs
// and the command fails.
func TestLadoBrowserRefusesOutsideAWorkerItIsOnFor(t *testing.T) {
	for _, missing := range []string{domain.LadoBrowserEnv, "AO_SESSION_ID", "AO_DATA_DIR"} {
		t.Run(missing, func(t *testing.T) {
			ladoBrowserWorker(t)
			t.Setenv(missing, "")
			calls := ladoBrowserCalls(t, nil)
			_, _, err := executeCLI(t, ladoBrowserDeps(), "lado", "browser", "open", "http://127.0.0.1:5199")
			if err == nil || ExitCode(err) == 0 {
				t.Fatalf("err = %v (exit %d), want a failure", err, ExitCode(err))
			}
			if missing == domain.LadoBrowserEnv && !strings.Contains(err.Error(), "the browser is off for this session's role or by this project's LADO settings") {
				t.Fatalf("err = %v", err)
			}
			if len(*calls) != 0 {
				t.Fatalf("node ran: %+v", *calls)
			}
		})
	}
}

func TestLadoBrowserRefusesWhatReachesPastTheSession(t *testing.T) {
	ladoBrowserWorker(t)
	calls := ladoBrowserCalls(t, nil)
	for _, args := range [][]string{
		{"kill-all"},
		{"attach", "--cdp=http://127.0.0.1:9222"},
		{"open", "--profile", "/home/someone/.config/google-chrome"},
		{"open", "--extension"},
		{"-s=Other", "open"},
	} {
		_, _, err := executeCLI(t, ladoBrowserDeps(), append([]string{"lado", "browser"}, args...)...)
		if err == nil || ExitCode(err) != 2 {
			t.Fatalf("%q: err = %v (exit %d), want a usage error", args, err, ExitCode(err))
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("node ran: %+v", *calls)
	}
}

// A sandboxed Codex session hears why it cannot use the browser and how to
// report it, and node never runs.
func TestLadoBrowserTellsASandboxedSessionToReportStatusNone(t *testing.T) {
	ladoBrowserWorker(t)
	t.Setenv("CODEX_SANDBOX_NETWORK_DISABLED", "1")
	calls := ladoBrowserCalls(t, nil)
	_, _, err := executeCLI(t, ladoBrowserDeps(), "lado", "browser", "open", "http://127.0.0.1:5199")
	if err == nil || ExitCode(err) == 0 {
		t.Fatalf("err = %v, want a failure", err)
	}
	for _, want := range []string{"sandbox", "status: none"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("err %q lacks %q", err, want)
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("node ran: %+v", *calls)
	}
}

func TestLadoBrowserPassesThePlaywrightExitCodeOn(t *testing.T) {
	ladoBrowserWorker(t)
	ladoBrowserCalls(t, func(ladoBrowserCall) int { return 3 })
	_, _, err := executeCLI(t, ladoBrowserDeps(), "lado", "browser", "click", "e12")
	if ExitCode(err) != 3 {
		t.Fatalf("exit = %d (%v), want 3", ExitCode(err), err)
	}
}

func TestLadoBrowserAsksForSetupWhenNotInstalled(t *testing.T) {
	data := ladoBrowserWorker(t)
	if err := os.RemoveAll(domain.LadoBrowserToolsDir(data)); err != nil {
		t.Fatal(err)
	}
	calls := ladoBrowserCalls(t, nil)
	_, _, err := executeCLI(t, ladoBrowserDeps(), "lado", "browser", "open", "http://127.0.0.1:5199")
	if err == nil || !strings.Contains(err.Error(), "ao lado browser setup") {
		t.Fatalf("err = %v", err)
	}
	if len(*calls) != 0 {
		t.Fatalf("node ran: %+v", *calls)
	}
}

func TestLadoBrowserStatusShowsTheInstallAndTheSessionFolder(t *testing.T) {
	data := ladoBrowserWorker(t)
	pkg := filepath.Join(domain.LadoBrowserPlaywrightDir(data), "node_modules", "playwright-core", "package.json")
	if err := os.WriteFile(pkg, []byte(`{"name":"playwright-core","version":"1.60.0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(domain.LadoBrowserBrowsersPath(data), "chromium-1223"), 0o750); err != nil {
		t.Fatal(err)
	}
	out, _, err := executeCLI(t, ladoBrowserDeps(), "lado", "browser", "status")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"playwright-core: 1.60.0", "chromium: chromium-1223", "session folder: " + domain.LadoBrowserSessionDir(data, "lado-worker-1")} {
		if !strings.Contains(out, want) {
			t.Fatalf("status %q lacks %q", out, want)
		}
	}
}

// Setup installs playwright-core through a temporary folder and downloads
// Chromium into LADO's browsers folder; a second setup skips npm.
func TestLadoBrowserSetupInstallsUnderTheDataFolder(t *testing.T) {
	data := ladoBrowserWorker(t)
	if err := os.RemoveAll(domain.LadoBrowserToolsDir(data)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PLAYWRIGHT_BROWSERS_PATH", "/home/someone/.cache/ms-playwright")
	calls := ladoBrowserCalls(t, func(call ladoBrowserCall) int {
		if filepath.Base(call.Name) == "npm" {
			pkg := filepath.Join(call.Dir, "node_modules", "playwright-core")
			_ = os.MkdirAll(pkg, 0o750)
			_ = os.WriteFile(filepath.Join(pkg, "cli.js"), []byte("// fake\n"), 0o600)
			_ = os.MkdirAll(filepath.Join(pkg, "lib", "tools", "cli-client"), 0o750)
			_ = os.WriteFile(filepath.Join(pkg, "lib", "tools", "cli-client", "cli.js"), []byte("// fake\n"), 0o600)
			_ = os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"version": "1.60.0"}`), 0o600)
		}
		return 0
	})
	deps := ladoBrowserDeps()
	deps.CommandOutput = func(context.Context, string, ...string) ([]byte, error) { return []byte("v22.12.0\n"), nil }
	for round := 1; round <= 2; round++ {
		if _, errOut, err := executeCLI(t, deps, "lado", "browser", "setup"); err != nil {
			t.Fatalf("setup %d: %v\nstderr=%s", round, err, errOut)
		}
	}
	var npm, install []ladoBrowserCall
	for _, call := range *calls {
		switch filepath.Base(call.Name) {
		case "npm":
			npm = append(npm, call)
		case "node":
			install = append(install, call)
		}
	}
	if len(npm) != 1 || !strings.Contains(strings.Join(npm[0].Args, " "), "playwright-core@1.60.0") {
		t.Fatalf("npm calls = %+v", npm)
	}
	if filepath.Dir(npm[0].Dir) != filepath.Dir(domain.LadoBrowserPlaywrightDir(data)) {
		t.Fatalf("npm ran in %q, not beside the install folder", npm[0].Dir)
	}
	if len(install) != 2 || !reflect.DeepEqual(install[0].Args[1:], []string{"install", "--no-shell", "chromium"}) {
		t.Fatalf("browser installs = %+v", install)
	}
	want := "PLAYWRIGHT_BROWSERS_PATH=" + domain.LadoBrowserBrowsersPath(data)
	var paths []string
	for _, kv := range install[0].Env {
		if strings.HasPrefix(kv, "PLAYWRIGHT_BROWSERS_PATH=") {
			paths = append(paths, kv)
		}
	}
	if !reflect.DeepEqual(paths, []string{want}) {
		t.Fatalf("browsers path = %q, want %q", paths, want)
	}
	if ladoBrowserInstalledVersion(data) != "1.60.0" {
		t.Fatal("playwright-core is not in place")
	}
	leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(domain.LadoBrowserPlaywrightDir(data)), ".install-*"))
	if len(leftovers) != 0 {
		t.Fatalf("temporary folders left: %q", leftovers)
	}
}

func TestLadoBrowserSetupNeedsARecentNode(t *testing.T) {
	ladoBrowserWorker(t)
	calls := ladoBrowserCalls(t, nil)
	deps := ladoBrowserDeps()
	deps.CommandOutput = func(context.Context, string, ...string) ([]byte, error) { return []byte("v16.20.0\n"), nil }
	_, _, err := executeCLI(t, deps, "lado", "browser", "setup")
	if err == nil || !strings.Contains(err.Error(), "node 18 or later") {
		t.Fatalf("err = %v", err)
	}
	if len(*calls) != 0 {
		t.Fatalf("ran: %+v", *calls)
	}
}

// Inside a session the browser is off for, setup and status refuse too.
func TestLadoBrowserSetupRefusesARoleTheBrowserIsOffFor(t *testing.T) {
	ladoBrowserWorker(t)
	t.Setenv(domain.LadoBrowserEnv, "")
	calls := ladoBrowserCalls(t, nil)
	for _, sub := range []string{"setup", "status"} {
		_, _, err := executeCLI(t, ladoBrowserDeps(), "lado", "browser", sub)
		if err == nil || !strings.Contains(err.Error(), "the browser is off for this session's role or by this project's LADO settings") {
			t.Fatalf("%s: err = %v", sub, err)
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("ran: %+v", *calls)
	}
}
