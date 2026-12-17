package controllers

import "github.com/aoagents/agent-orchestrator/backend/internal/domain"

// LadoClaudeChromeSettingsResponse is the Claude in Chrome setting.
type LadoClaudeChromeSettingsResponse struct {
	// ChatSessions covers Claude Code Chat sessions a person works in.
	ChatSessions bool `json:"chatSessions"`
	// LadoWorkers covers the workers LADO starts itself.
	LadoWorkers bool `json:"ladoWorkers"`
}

// UpdateLadoClaudeChromeRequest replaces the setting. Both fields are
// required. Turning either on needs a human-presence proof over these exact
// bytes; turning off needs none.
type UpdateLadoClaudeChromeRequest struct {
	ChatSessions *bool `json:"chatSessions" nullable:"false"`
	LadoWorkers  *bool `json:"ladoWorkers" nullable:"false"`
}

// LadoSessionClaudeChromeResponse is one session's Claude in Chrome state.
// Supported is false for anything but a Claude Code Chat session.
type LadoSessionClaudeChromeResponse struct {
	SessionID string `json:"sessionId"`
	Supported bool   `json:"supported"`
	// Enabled says whether the session has (basis launch) or will get
	// (basis setting) Claude in Chrome.
	Enabled bool `json:"enabled"`
	// Basis is launch when the running controller started with this value,
	// setting when the next start gets it.
	Basis string `json:"basis,omitempty" enum:"launch,setting"`
	// Kind says which setting covers the session.
	Kind string `json:"kind,omitempty" enum:"chat,lado_worker"`
	// SettingOn is the current setting for the session's kind.
	SettingOn bool `json:"settingOn"`
}

// LadoClaudeChromeNativeHostResponse is one browser's Claude native host
// manifest as the daemon read it.
type LadoClaudeChromeNativeHostResponse struct {
	// Browser is the browser whose folder or registry key names the manifest.
	Browser string `json:"browser"`
	// Host is claude_code (com.anthropic.claude_code_browser_extension) or
	// claude_desktop (com.anthropic.claude_browser_extension).
	Host         string `json:"host" enum:"claude_code,claude_desktop"`
	ManifestPath string `json:"manifestPath"`
	// TargetPath is the manifest's path value.
	TargetPath string `json:"targetPath,omitempty"`
	// State is ok when the target is a file, target_missing when it is not
	// there, manifest_missing when a registry value names a missing manifest
	// and unreadable when the manifest cannot be read or has no path.
	State string `json:"state" enum:"ok,target_missing,manifest_missing,unreadable"`
	// HomeSessionID is the LADO session whose config home holds the target
	// or the manifest.
	HomeSessionID string `json:"homeSessionId,omitempty"`
}

// LadoClaudeChromeNativeHostsResponse is every Claude native host manifest
// found. Broken is true when a Claude Code host is not ok, and
// DesktopHostFound when a Claude Desktop host exists, which the extension
// picks first.
type LadoClaudeChromeNativeHostsResponse struct {
	Hosts            []LadoClaudeChromeNativeHostResponse `json:"hosts"`
	Broken           bool                                 `json:"broken"`
	DesktopHostFound bool                                 `json:"desktopHostFound"`
}

func ladoClaudeChromeNativeHostsResponse(h domain.LadoChromeNativeHosts) LadoClaudeChromeNativeHostsResponse {
	out := LadoClaudeChromeNativeHostsResponse{
		Hosts: make([]LadoClaudeChromeNativeHostResponse, 0, len(h.Hosts)), Broken: h.Broken, DesktopHostFound: h.DesktopHostFound,
	}
	for _, host := range h.Hosts {
		out.Hosts = append(out.Hosts, LadoClaudeChromeNativeHostResponse{
			Browser: host.Browser, Host: string(host.Host), ManifestPath: host.ManifestPath,
			TargetPath: host.TargetPath, State: string(host.State), HomeSessionID: string(host.HomeSessionID),
		})
	}
	return out
}

func ladoClaudeChromeSettingsResponse(s domain.LadoClaudeChromeSettings) LadoClaudeChromeSettingsResponse {
	return LadoClaudeChromeSettingsResponse{ChatSessions: s.ChatSessions, LadoWorkers: s.LadoWorkers}
}

func ladoSessionClaudeChromeResponse(id domain.SessionID, s domain.LadoSessionChrome) LadoSessionClaudeChromeResponse {
	return LadoSessionClaudeChromeResponse{
		SessionID: string(id), Supported: s.Supported, Enabled: s.Enabled,
		Basis: string(s.Basis), Kind: string(s.Kind), SettingOn: s.SettingOn,
	}
}
