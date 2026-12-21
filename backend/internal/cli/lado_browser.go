package cli

// `ao lado browser` (LADO fork, issue #189) runs the official Playwright agent
// CLI for one LADO worker session in a browser of its own. Every command but
// setup and status goes to playwright-core's cli-client with the environment
// and working folder ladobrowser.LaunchPlan works out, so the CLI and the
// daemon's sweeper agree on where the session's sockets and profile live.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/datadirlock"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	aoprocess "github.com/aoagents/agent-orchestrator/backend/internal/process"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladobrowser"
)

// ladoBrowserMinNode is the oldest node major the Playwright CLI runs on.
const ladoBrowserMinNode = 18

// ladoBrowserSetupWait bounds how long setup waits for another worker's setup.
const ladoBrowserSetupWait = 15 * time.Minute

// ladoBrowserSetupLock is the lock file under the Playwright tools folder.
const ladoBrowserSetupLock = ".setup.lock"

// ladoBrowserSandboxed is what a sandboxed session hears instead of a browser.
const ladoBrowserSandboxed = "this session runs in a sandbox, so it cannot use the LADO browser: the browser writes outside the worktree and starts its own processes. " +
	"Do not work around it. Write the verify run as `status: none` with this reason"

// errLadoBrowserOff is the answer outside a role the browser is on for. It
// names the project's settings (#193) too: a worker restarted after they
// changed may still have a prompt that points at the browser.
var errLadoBrowserOff = errors.New("the browser is off for this session's role or by this project's LADO settings")

// ladoBrowserCall is one program the wrapper runs.
type ladoBrowserCall struct {
	Name   string
	Args   []string
	Dir    string
	Env    []string
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
}

// ladoBrowserRun runs call and returns its exit code. A non-nil error means
// the program did not run or did not finish. Tests replace it.
var ladoBrowserRun = func(ctx context.Context, call ladoBrowserCall) (int, error) {
	cmd := aoprocess.CommandContext(ctx, call.Name, call.Args...) //nolint:gosec // node or npm with the wrapper's own arguments, no shell.
	cmd.Dir = call.Dir
	cmd.Env = call.Env
	cmd.Stdin = call.Stdin
	cmd.Stdout = call.Stdout
	cmd.Stderr = call.Stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), nil
	}
	if err != nil {
		return -1, err
	}
	return 0, nil
}

func newLadoBrowserCommand(ctx *commandContext) *cobra.Command {
	return &cobra.Command{
		Use:   "browser <setup|status|playwright-cli command...>",
		Short: "Open and check pages in this session's own isolated browser (LADO single, part and integration workers)",
		Long: "Runs the Playwright agent CLI (playwright-core " + domain.LadoBrowserPlaywrightVersion + ") in a browser of this session's own, " +
			"under AO's data folder: not your Chrome and not Claude in Chrome.\n\n" +
			"  ao lado browser setup                         Install the CLI and Chromium under AO's data folder (needs node 18+ and npm)\n" +
			"  ao lado browser status                        Show what is installed and this session's browser folder\n" +
			"  ao lado browser open http://127.0.0.1:5173    Any other Playwright CLI command, as `playwright-cli` takes it\n\n" +
			"The skill at " + filepath.Join("<data>", "lado", "skills", domain.LadoBrowserSkillName, "SKILL.md") + " lists the commands.",
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
				return cmd.Help()
			}
			if len(args) == 0 {
				return usageError{errors.New("usage: ao lado browser <setup|status|command...>; see ao lado browser --help")}
			}
			switch args[0] {
			case "setup":
				return ctx.ladoBrowserSetup(cmd, args[1:])
			case "status":
				return ctx.ladoBrowserStatus(cmd, args[1:])
			}
			return ctx.ladoBrowserPlaywright(cmd, args)
		},
	}
}

// ladoBrowserSession is the session a Playwright command runs for: the role
// mark, the session id and the data folder must all be there.
func ladoBrowserSession() (session, dataDir string, err error) {
	if os.Getenv(domain.LadoBrowserEnv) != "1" {
		return "", "", exitError{code: 1, err: errLadoBrowserOff}
	}
	session = strings.TrimSpace(os.Getenv("AO_SESSION_ID"))
	if session == "" {
		return "", "", usageError{errors.New("usage: run this inside a LADO worker's session (AO_SESSION_ID is not set)")}
	}
	dataDir = strings.TrimSpace(os.Getenv("AO_DATA_DIR"))
	if dataDir == "" {
		return "", "", usageError{errors.New("usage: run this inside a LADO worker's session (AO_DATA_DIR is not set)")}
	}
	return session, dataDir, nil
}

// ladoBrowserToolsDataDir is the data folder setup and status work on. Inside
// a session they need the role mark too; from a person's own terminal they
// use AO's data folder.
func ladoBrowserToolsDataDir() (string, error) {
	if strings.TrimSpace(os.Getenv("AO_SESSION_ID")) != "" && os.Getenv(domain.LadoBrowserEnv) != "1" {
		return "", exitError{code: 1, err: errLadoBrowserOff}
	}
	if dataDir := strings.TrimSpace(os.Getenv("AO_DATA_DIR")); dataDir != "" {
		return dataDir, nil
	}
	cfg, err := config.Load()
	if err != nil {
		return "", fmt.Errorf("find AO's data folder: %w", err)
	}
	return cfg.DataDir, nil
}

func (c *commandContext) ladoBrowserPlaywright(cmd *cobra.Command, args []string) error {
	session, dataDir, err := ladoBrowserSession()
	if err != nil {
		return err
	}
	if err := ladobrowser.CheckArgs(args); err != nil {
		return usageError{err}
	}
	plan, err := ladobrowser.LaunchPlan(dataDir, session, os.Environ())
	if err != nil {
		return err
	}
	if err := ladobrowser.Prepare(plan); err != nil {
		if errors.Is(err, ladobrowser.ErrSandboxed) {
			return exitError{code: 1, err: errors.New(ladoBrowserSandboxed)}
		}
		return err
	}
	if _, err := os.Stat(plan.NodeArgs[0]); err != nil {
		return errors.New("the LADO browser is not installed: run `ao lado browser setup` first")
	}
	node, err := c.deps.LookPath("node")
	if err != nil {
		return errors.New("the LADO browser needs node " + strconv.Itoa(ladoBrowserMinNode) + " or later on PATH")
	}
	code, err := ladoBrowserRun(cmd.Context(), ladoBrowserCall{
		Name:   node,
		Args:   append(append([]string{}, plan.NodeArgs...), args...),
		Dir:    plan.Cwd,
		Env:    plan.Env,
		Stdin:  cmd.InOrStdin(),
		Stdout: cmd.OutOrStdout(),
		Stderr: cmd.ErrOrStderr(),
	})
	if err != nil {
		return fmt.Errorf("run the Playwright CLI: %w", err)
	}
	if code != 0 {
		return exitError{code: code, err: fmt.Errorf("the Playwright CLI exited with code %d", code)}
	}
	return nil
}

func (c *commandContext) ladoBrowserStatus(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return usageError{errors.New("usage: ao lado browser status")}
	}
	dataDir, err := ladoBrowserToolsDataDir()
	if err != nil {
		return err
	}
	var b strings.Builder
	if version := ladoBrowserInstalledVersion(dataDir); version != "" {
		fmt.Fprintf(&b, "playwright-core: %s at %s\n", version, domain.LadoBrowserPlaywrightDir(dataDir))
	} else {
		b.WriteString("playwright-core: not installed (run `ao lado browser setup`)\n")
	}
	if browsers := ladoBrowserChromium(dataDir); len(browsers) > 0 {
		fmt.Fprintf(&b, "chromium: %s\n", strings.Join(browsers, ", "))
	} else {
		b.WriteString("chromium: not installed (run `ao lado browser setup`)\n")
	}
	if session := strings.TrimSpace(os.Getenv("AO_SESSION_ID")); session != "" {
		fmt.Fprintf(&b, "session folder: %s\n", domain.LadoBrowserSessionDir(dataDir, domain.SessionID(session)))
	}
	_, err = io.WriteString(cmd.OutOrStdout(), b.String())
	return err
}

var ladoBrowserVersionField = regexp.MustCompile(`"version"\s*:\s*"([^"]+)"`)

// ladoBrowserInstalledVersion is the installed playwright-core version, or "".
func ladoBrowserInstalledVersion(dataDir string) string {
	if _, err := os.Stat(ladobrowser.CLIScript(dataDir)); err != nil {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(domain.LadoBrowserPlaywrightDir(dataDir), "node_modules", "playwright-core", "package.json"))
	if err != nil {
		return ""
	}
	if m := ladoBrowserVersionField.FindSubmatch(raw); m != nil {
		return string(m[1])
	}
	return ""
}

// ladoBrowserChromium lists the Chromium builds in the browsers folder.
func ladoBrowserChromium(dataDir string) []string {
	entries, err := os.ReadDir(domain.LadoBrowserBrowsersPath(dataDir))
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "chromium") {
			names = append(names, e.Name())
		}
	}
	return names
}

var ladoBrowserNodeMajor = regexp.MustCompile(`^v?(\d+)\.`)

func (c *commandContext) ladoBrowserSetup(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return usageError{errors.New("usage: ao lado browser setup")}
	}
	dataDir, err := ladoBrowserToolsDataDir()
	if err != nil {
		return err
	}
	ctx := cmd.Context()
	node, err := c.deps.LookPath("node")
	if err != nil {
		return errors.New("setup needs node " + strconv.Itoa(ladoBrowserMinNode) + " or later on PATH: install Node.js and run it again")
	}
	raw, err := c.deps.CommandOutput(ctx, node, "--version")
	if err != nil {
		return fmt.Errorf("setup could not run node --version: %w", err)
	}
	m := ladoBrowserNodeMajor.FindStringSubmatch(strings.TrimSpace(string(raw)))
	if m == nil {
		return fmt.Errorf("setup could not read the node version %q", strings.TrimSpace(string(raw)))
	}
	if major, _ := strconv.Atoi(m[1]); major < ladoBrowserMinNode {
		return fmt.Errorf("setup needs node %d or later, and node on PATH is %s: install a newer Node.js and run it again", ladoBrowserMinNode, strings.TrimSpace(string(raw)))
	}
	npm, err := c.deps.LookPath("npm")
	if err != nil {
		return errors.New("setup needs npm on PATH: install it with Node.js and run it again")
	}

	pkgDir := domain.LadoBrowserPlaywrightDir(dataDir)
	parent := filepath.Dir(pkgDir)
	lock, err := datadirlock.AcquireNamed(ctx, parent, ladoBrowserSetupLock, ladoBrowserSetupWait)
	if err != nil {
		return fmt.Errorf("setup is running elsewhere: %w", err)
	}
	defer func() { _ = lock.Release() }()

	out, errOut := cmd.OutOrStdout(), cmd.ErrOrStderr()
	env := ladoBrowserSetupEnv(os.Environ(), dataDir)
	if ladoBrowserInstalledVersion(dataDir) == domain.LadoBrowserPlaywrightVersion {
		if _, err := fmt.Fprintf(out, "playwright-core %s is already at %s\n", domain.LadoBrowserPlaywrightVersion, pkgDir); err != nil {
			return err
		}
	} else {
		if err := ladoBrowserInstallPackage(ctx, npm, parent, pkgDir, env, out, errOut); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(out, "Installed playwright-core %s at %s\n", domain.LadoBrowserPlaywrightVersion, pkgDir); err != nil {
			return err
		}
	}
	pkgCLI := filepath.Join(pkgDir, "node_modules", "playwright-core", "cli.js")
	code, err := ladoBrowserRun(ctx, ladoBrowserCall{
		Name: node, Args: []string{pkgCLI, "install", "--no-shell", "chromium"},
		Dir: parent, Env: env, Stdout: out, Stderr: errOut,
	})
	if err != nil {
		return fmt.Errorf("setup could not download Chromium: %w", err)
	}
	if code != 0 {
		return exitError{code: code, err: fmt.Errorf("setup could not download Chromium: the Playwright installer exited with code %d", code)}
	}
	_, err = fmt.Fprintf(out, "Chromium is at %s\n", domain.LadoBrowserBrowsersPath(dataDir))
	return err
}

// ladoBrowserInstallPackage installs playwright-core into a temporary folder
// beside pkgDir and renames it into place, so a stopped setup leaves no half
// installed folder behind.
func ladoBrowserInstallPackage(ctx context.Context, npm, parent, pkgDir string, env []string, out, errOut io.Writer) error {
	tmp, err := os.MkdirTemp(parent, ".install-")
	if err != nil {
		return fmt.Errorf("setup could not create a folder under %s: %w", parent, err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if err := os.WriteFile(filepath.Join(tmp, "package.json"), []byte("{\"private\": true}\n"), 0o600); err != nil {
		return fmt.Errorf("setup could not write package.json: %w", err)
	}
	code, err := ladoBrowserRun(ctx, ladoBrowserCall{
		Name: npm,
		Args: []string{"install", "--no-audit", "--no-fund", "--ignore-scripts", "playwright-core@" + domain.LadoBrowserPlaywrightVersion},
		Dir:  tmp, Env: env, Stdout: out, Stderr: errOut,
	})
	if err != nil {
		return fmt.Errorf("setup could not run npm: %w", err)
	}
	if code != 0 {
		return exitError{code: code, err: fmt.Errorf("setup could not install playwright-core: npm exited with code %d", code)}
	}
	if _, err := os.Stat(filepath.Join(tmp, "node_modules", "playwright-core", "cli.js")); err != nil {
		return errors.New("setup could not install playwright-core: npm finished without it")
	}
	if err := os.RemoveAll(pkgDir); err != nil {
		return fmt.Errorf("setup could not replace %s: %w", pkgDir, err)
	}
	if err := os.Rename(tmp, pkgDir); err != nil {
		return fmt.Errorf("setup could not move playwright-core into %s: %w", pkgDir, err)
	}
	return nil
}

// ladoBrowserSetupEnv is environ without inherited Playwright settings, with
// the LADO browsers folder.
func ladoBrowserSetupEnv(environ []string, dataDir string) []string {
	env := make([]string, 0, len(environ)+1)
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		upper := strings.ToUpper(name)
		if strings.HasPrefix(upper, "PLAYWRIGHT_") || strings.HasPrefix(upper, "PWTEST_") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, ladobrowser.EnvBrowsersPath+"="+domain.LadoBrowserBrowsersPath(dataDir))
}
