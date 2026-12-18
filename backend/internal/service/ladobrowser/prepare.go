package ladobrowser

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// The environment Codex sets on the commands it runs in its sandbox:
// CODEX_SANDBOX_NETWORK_DISABLED=1 when the sandbox has no network (Linux
// and macOS), CODEX_SANDBOX=seatbelt on macOS. Either means the session runs
// in workspace-write, where the browser cannot write its folder outside the
// worktree, start a detached daemon or download anything.
const (
	EnvCodexSandboxNetworkDisabled = "CODEX_SANDBOX_NETWORK_DISABLED"
	EnvCodexSandbox                = "CODEX_SANDBOX"
)

var (
	// ErrSandboxed is returned when the session runs in a sandbox that
	// cannot run the browser: the session folder cannot be written, or Codex
	// says it sandboxed the command.
	ErrSandboxed = errors.New("this session runs in a sandbox that cannot run the LADO browser")
	// ErrConfigPresent is returned when the session folder holds a
	// Playwright config file, which could point the browser at a profile
	// or endpoint the flag checks refuse.
	ErrConfigPresent = errors.New("the LADO browser session folder holds a Playwright config file (.playwright/cli.config.json); the wrapper does not run with one")
)

// Prepare creates plan's session folder: an empty .playwright folder that
// fixes Playwright's workspace there, the d, s, t, out and r folders, and the
// session file holding the session id, which it writes each time so a
// sandbox that blocks writes outside the worktree shows at once. It refuses
// a folder holding .playwright/cli.config.json.
func Prepare(plan Plan) error {
	if plan.Dir == "" {
		return ErrNoSession
	}
	if sandboxSignal(plan.Env) {
		return ErrSandboxed
	}
	cfg := filepath.Join(plan.Dir, workspaceMarker, configFile)
	if _, err := os.Lstat(cfg); err == nil {
		return ErrConfigPresent
	} else if !errors.Is(err, fs.ErrNotExist) {
		return sandboxedOr(err)
	}
	for _, sub := range []string{workspaceMarker, daemonSub, socketsSub, tempSub, outputSub, registrySub} {
		if err := os.MkdirAll(filepath.Join(plan.Dir, sub), 0o700); err != nil {
			return sandboxedOr(err)
		}
	}
	if err := os.WriteFile(filepath.Join(plan.Dir, sessionFile), []byte(plan.SessionID+"\n"), 0o600); err != nil {
		return sandboxedOr(err)
	}
	return nil
}

// sandboxSignal reports whether env carries Codex's sandbox marks.
func sandboxSignal(env []string) bool {
	for _, kv := range env {
		name, value, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(name) {
		case EnvCodexSandboxNetworkDisabled:
			if strings.TrimSpace(value) == "1" {
				return true
			}
		case EnvCodexSandbox:
			if strings.TrimSpace(value) != "" {
				return true
			}
		}
	}
	return false
}

// sandboxedOr reads a write refused by the file system (permission or a
// read-only mount) as the sandbox, and returns other errors as they are.
func sandboxedOr(err error) error {
	if errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EROFS) || errors.Is(err, syscall.EPERM) {
		return errors.Errorf("%w: %v", ErrSandboxed, err)
	}
	return err
}
