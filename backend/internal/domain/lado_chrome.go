package domain

import "strings"

// LadoClaudeChromeSettings says which Claude Code Chat sessions start with
// Claude in Chrome (the browser extension's mcp__claude-in-chrome__* tools).
// It is one daemon-wide setting, not per project.
type LadoClaudeChromeSettings struct {
	// ChatSessions covers every Claude Code Chat session a person works in,
	// including the orchestrator and `ao spawn` workers.
	ChatSessions bool `json:"chatSessions"`
	// LadoWorkers covers the sessions LADO starts itself: dispatch, part,
	// merge, integration and plan workers. Off by default because they act
	// in the signed-in, real Chrome without a person watching.
	LadoWorkers bool `json:"ladoWorkers"`
}

// DefaultLadoClaudeChromeSettings is the value before anyone changed it.
func DefaultLadoClaudeChromeSettings() LadoClaudeChromeSettings {
	return LadoClaudeChromeSettings{ChatSessions: true, LadoWorkers: false}
}

// LadoClaudeChromeEnv turns Claude in Chrome on ("1") or off ("0") for a
// Claude Code process. SDK sessions are non-interactive, so Claude Code
// ignores its own "enabled by default" choice there and reads only this.
const LadoClaudeChromeEnv = "CLAUDE_CODE_ENABLE_CFC"

// LadoChromeBasis says where a session's Claude in Chrome answer comes from.
type LadoChromeBasis string

const (
	// LadoChromeBasisLaunch is the value the running controller started with.
	LadoChromeBasisLaunch LadoChromeBasis = "launch"
	// LadoChromeBasisSetting is the value the next controller start will get.
	LadoChromeBasisSetting LadoChromeBasis = "setting"
)

// LadoChromeSessionKind says which setting covers a session.
type LadoChromeSessionKind string

// The session kinds: a person's Chat session, or a worker LADO started.
const (
	LadoChromeKindChat       LadoChromeSessionKind = "chat"
	LadoChromeKindLadoWorker LadoChromeSessionKind = "lado_worker"
)

// LadoSessionChrome is one session's Claude in Chrome state. Supported is
// false for anything but a Claude Code Chat session; the other fields are
// then empty. SettingOn is the current setting for the session's kind, so a
// client can tell "off in Settings" from "started before it was turned on".
type LadoSessionChrome struct {
	Supported bool
	Enabled   bool
	Basis     LadoChromeBasis
	Kind      LadoChromeSessionKind
	SettingOn bool
}

// IsLadoWorkerClientRequestID reports whether a session's client request id
// marks a worker LADO started: every one of them begins with "lado:".
func IsLadoWorkerClientRequestID(id string) bool {
	return strings.HasPrefix(id, ladoClientRequestPrefix)
}

// LadoChromeHost names one of the two Anthropic native messaging hosts the
// Claude browser extension looks for (#185).
type LadoChromeHost string

const (
	// LadoChromeHostClaudeCode is com.anthropic.claude_code_browser_extension,
	// the host Claude Code writes when it starts with Claude in Chrome.
	LadoChromeHostClaudeCode LadoChromeHost = "claude_code"
	// LadoChromeHostClaudeDesktop is com.anthropic.claude_browser_extension,
	// Claude Desktop's host, which the extension picks first when it exists.
	LadoChromeHostClaudeDesktop LadoChromeHost = "claude_desktop"
)

// LadoChromeHostState says whether a native host manifest leads to a file
// the browser can start.
type LadoChromeHostState string

const (
	// LadoChromeHostOK means the manifest's path is a regular file.
	LadoChromeHostOK LadoChromeHostState = "ok"
	// LadoChromeHostTargetMissing means the manifest's path does not exist.
	LadoChromeHostTargetMissing LadoChromeHostState = "target_missing"
	// LadoChromeHostManifestMissing means a registry value names a manifest file
	// that does not exist (Windows).
	LadoChromeHostManifestMissing LadoChromeHostState = "manifest_missing"
	// LadoChromeHostUnreadable means the manifest could not be read, is not JSON
	// or has no path.
	LadoChromeHostUnreadable LadoChromeHostState = "unreadable"
)

// LadoChromeNativeHost is one browser's native host manifest as LADO read
// it. LADO only reads these files; Claude Code and Claude Desktop write them.
type LadoChromeNativeHost struct {
	Browser      string
	Host         LadoChromeHost
	ManifestPath string
	// TargetPath is the manifest's path value, empty when it has none.
	TargetPath string
	State      LadoChromeHostState
	// HomeSessionID is the LADO session whose config home holds the target
	// or the manifest, empty when neither is in one.
	HomeSessionID SessionID
}

// LadoChromeNativeHosts is every native host manifest found. Broken is true
// when a Claude Code host is not ok; DesktopHostFound when a Claude Desktop
// host exists, which the extension would pick first.
type LadoChromeNativeHosts struct {
	Hosts            []LadoChromeNativeHost
	Broken           bool
	DesktopHostFound bool
}
