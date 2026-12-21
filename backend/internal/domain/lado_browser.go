package domain

// LADO fork: the isolated Playwright CLI LADO execution workers open pages
// with (issue #189). `ao lado browser` wraps the official agent CLI of
// playwright-core (lib/tools/cli-client) in an environment of its own per
// session: its registry, sockets, output, temporary profile and workspace key
// all live under <dataDir>/lado/browser/<key>/ (service/ladobrowser). Only the
// roles LadoBrowserEnabledFor names get the launch mark the wrapper requires;
// the read-only roles' hooks never allow the command either.

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
)

const (
	// LadoBrowserEnv marks, with the value "1", the launch environment of a
	// session whose role may open the isolated browser
	// (LadoBrowserEnabledFor). `ao lado browser` refuses to run without it,
	// and every other session loses a value it inherited.
	LadoBrowserEnv = "AO_LADO_BROWSER"
	// LadoBrowserPlaywrightVersion is the playwright-core release `ao lado
	// browser setup` installs and the wrapper runs. The wrapper relies on
	// that release's environment names and workspace lookup
	// (docs/LJY-PRD/TDD.md, #189): check them again before raising it.
	LadoBrowserPlaywrightVersion = "1.60.0"
	// LadoBrowserSkillName is the folder name of LADO's built-in browser
	// skill.
	LadoBrowserSkillName = "lado-browser"
	// ladoBrowserSessionKeyLen is how many hex digits of the session id's
	// sha256 name a session's folder: short, so the socket and Chrome
	// singleton paths under it stay within the Unix socket path limit.
	ladoBrowserSessionKeyLen = 12
)

// LadoBrowserEnabledFor reports whether the session with clientRequestID
// may open the isolated browser: a single worker, a part worker or an
// integration worker. A merge or resolve worker only merges branches, and the
// integration worker sees the merged result; plan workers, critics,
// gardeners, judges, part reviewers, analysts, orchestrators, automations and
// sessions LADO did not start get no browser.
func LadoBrowserEnabledFor(clientRequestID string) bool {
	r, ok := ParseLadoRunClientRequestID(clientRequestID)
	if !ok {
		return false
	}
	switch r.Role {
	case LadoRoleSingle, LadoRolePart, LadoRoleIntegration:
		return true
	}
	return false
}

// LadoBrowserRoles is a project's setting of the isolated browser for its
// execution workers (issue #193), stored with its LADO settings. The fields
// say which roles are off, so the zero value keeps the browser on for all
// three, as LadoBrowserEnabledFor has it. No read-only role has a field here:
// the setting only narrows that table.
type LadoBrowserRoles struct {
	SingleOff      bool
	PartOff        bool
	IntegrationOff bool
}

// NewLadoBrowserRoles is the setting that turns the browser on for the roles
// given as true.
func NewLadoBrowserRoles(single, part, integration bool) LadoBrowserRoles {
	return LadoBrowserRoles{SingleOff: !single, PartOff: !part, IntegrationOff: !integration}
}

// Single says the browser is on for single workers.
func (r LadoBrowserRoles) Single() bool { return !r.SingleOff }

// Part says the browser is on for part workers.
func (r LadoBrowserRoles) Part() bool { return !r.PartOff }

// Integration says the browser is on for integration workers.
func (r LadoBrowserRoles) Integration() bool { return !r.IntegrationOff }

// Allows says the setting leaves the browser on for role, one of
// LadoRoleSingle, LadoRolePart and LadoRoleIntegration; it is off for every
// other role.
func (r LadoBrowserRoles) Allows(role string) bool {
	switch role {
	case LadoRoleSingle:
		return r.Single()
	case LadoRolePart:
		return r.Part()
	case LadoRoleIntegration:
		return r.Integration()
	}
	return false
}

// LadoBrowserEnabledWith reports whether the session with clientRequestID
// may open the isolated browser in a project set to roles: its role must have
// the browser (LadoBrowserEnabledFor) and the project must leave it on.
func LadoBrowserEnabledWith(clientRequestID string, roles LadoBrowserRoles) bool {
	if !LadoBrowserEnabledFor(clientRequestID) {
		return false
	}
	r, ok := ParseLadoRunClientRequestID(clientRequestID)
	return ok && roles.Allows(r.Role)
}

// LadoBrowserSessionKey is the folder name of a session's browser state: the
// first 12 hex digits of the sha256 of its id. An empty id gives "".
func LadoBrowserSessionKey(id SessionID) string {
	if strings.TrimSpace(string(id)) == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])[:ladoBrowserSessionKeyLen]
}

// LadoBrowserRoot is the folder that holds every session's browser state:
// <dataDir>/lado/browser. An empty dataDir gives "".
func LadoBrowserRoot(dataDir string) string {
	if strings.TrimSpace(dataDir) == "" {
		return ""
	}
	return filepath.Join(dataDir, "lado", "browser")
}

// LadoBrowserSessionDir is a session's browser folder:
// <dataDir>/lado/browser/<LadoBrowserSessionKey>. An empty dataDir or id
// gives "".
func LadoBrowserSessionDir(dataDir string, id SessionID) string {
	root, key := LadoBrowserRoot(dataDir), LadoBrowserSessionKey(id)
	if root == "" || key == "" {
		return ""
	}
	return filepath.Join(root, key)
}

// LadoBrowserToolsDir is LADO's tools folder: <dataDir>/lado/tools. An empty
// dataDir gives "".
func LadoBrowserToolsDir(dataDir string) string {
	if strings.TrimSpace(dataDir) == "" {
		return ""
	}
	return filepath.Join(dataDir, "lado", "tools")
}

// LadoBrowserPlaywrightDir is where `ao lado browser setup` installs
// playwright-core: <dataDir>/lado/tools/playwright/<version>. An empty
// dataDir gives "".
func LadoBrowserPlaywrightDir(dataDir string) string {
	tools := LadoBrowserToolsDir(dataDir)
	if tools == "" {
		return ""
	}
	return filepath.Join(tools, "playwright", LadoBrowserPlaywrightVersion)
}

// LadoBrowserBrowsersPath is the PLAYWRIGHT_BROWSERS_PATH of the isolated
// browser: <dataDir>/lado/tools/ms-playwright. An empty dataDir gives "".
func LadoBrowserBrowsersPath(dataDir string) string {
	tools := LadoBrowserToolsDir(dataDir)
	if tools == "" {
		return ""
	}
	return filepath.Join(tools, "ms-playwright")
}

// LadoBrowserSkillPath is where the daemon writes LADO's built-in browser
// skill: <dataDir>/lado/skills/lado-browser/SKILL.md. An empty dataDir gives
// "".
func LadoBrowserSkillPath(dataDir string) string {
	if strings.TrimSpace(dataDir) == "" {
		return ""
	}
	return filepath.Join(dataDir, "lado", "skills", LadoBrowserSkillName, "SKILL.md")
}
